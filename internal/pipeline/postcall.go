package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"linka/internal/dataset"
	"linka/internal/events"
	"linka/internal/llm"
	"linka/internal/model"
	"linka/internal/store"
)

func stage(name, status string, ms, tin, tout int) events.M {
	return events.M{"stage": name, "status": status, "ms": ms, "tokens_in": tin, "tokens_out": tout}
}

// PostCall runs the after-call pipeline of a live call and emits its events.
// endedAt is the wall time of call.ended (for ms_from_call_end).
func (p *Processor) PostCall(ctx context.Context, call *dataset.Call, segs []model.Segment, endedAt time.Time) error {
	rs := p.State()
	run := rs.Run
	id := call.ID
	agent := p.DS.Agent(call.AgentID)
	st, _ := p.Bus.Scene()

	p.publish("pipeline.stage", id, stage("analysis", "start", 0, 0, 0))
	res, err := p.Analyze(ctx, segs, llm.PostCall)
	if err != nil {
		p.publish("pipeline.stage", id, events.M{"stage": "analysis", "status": "done", "ms": 0, "tokens_in": 0, "tokens_out": 0, "error": err.Error()})
		return fmt.Errorf("analysis %s: %w", id, err)
	}
	a := res.Analysis
	lat := int(res.Latency.Milliseconds())
	p.publish("pipeline.stage", id, stage("analysis", "done", lat, res.TokensIn, res.TokensOut))
	p.publish("call.analyzed", id, events.M{"analysis": a, "latency_ms": lat})

	t0 := time.Now()
	p.publish("pipeline.stage", id, stage("mask", "start", 0, 0, 0))
	m := NewMasker(&call.Customer, a.PII)
	masked := m.Segments(segs)
	p.publish("pipeline.stage", id, stage("mask", "done", int(time.Since(t0).Milliseconds()), 0, 0))

	t1 := time.Now()
	p.publish("pipeline.stage", id, stage("index", "start", 0, 0, 0))
	cm := CallModel(call, "live", "live")
	cm.Resolved, cm.ResolutionType, cm.Topic = a.Resolved, a.ResolutionType, a.Topic
	cm.StEnd = st
	cm.SentimentEnd = &a.Sentiment.End
	if a.Device != nil && cm.Device == nil {
		cm.Device = a.Device
	}
	if err := p.Store.UpsertCall(ctx, run, cm); err != nil {
		return err
	}
	ix, err := p.MaskAndEmbed(ctx, call, segs, a, agent.Short, st)
	if err != nil {
		return err
	}
	ix.Masked = masked
	if err := p.SaveIndexed(ctx, run, id, st, a, lat, res.TokensIn, res.TokensOut, ix); err != nil {
		return err
	}
	var solID *string
	if ix.Solution != nil {
		solID = &ix.Solution.ID
	}
	msFromEnd := int(time.Since(endedAt).Milliseconds())
	p.publish("pipeline.stage", id, stage("index", "done", int(time.Since(t1).Milliseconds()), 0, 0))
	p.publish("rag.indexed", id, events.M{"chunks": len(ix.Chunks), "solution_id": solID, "ms_from_call_end": msFromEnd})
	rs.Metrics.AddIndex(msFromEnd)
	p.publish("metrics.snapshot", "", rs.Metrics.Snapshot())

	t2 := time.Now()
	p.publish("pipeline.stage", id, stage("cluster", "start", 0, 0, 0))
	asg := p.clusterStep(ctx, rs, id, ix.SigEmbedding, ix.MaskedA.IssueSignature, a.Resolved, st, solID)
	p.publish("pipeline.stage", id, stage("cluster", "done", int(time.Since(t2).Milliseconds()), 0, 0))

	// Incident first: only incident clusters get a runbook (needsRunbook).
	p.maybeIncident(ctx, rs, asg.Cluster.ID, st)
	// Live calls draft the runbook inline so the flow view shows the stage.
	if p.needsRunbook(rs, asg.Cluster.ID) {
		p.publish("pipeline.stage", id, stage("runbook", "start", 0, 0, 0))
		t3 := time.Now()
		tin, tout := p.draftRunbook(ctx, rs, asg.Cluster.ID)
		p.publish("pipeline.stage", id, stage("runbook", "done", int(time.Since(t3).Milliseconds()), tin, tout))
	}

	p.publish("call.completed", id, events.M{
		"topic": a.Topic, "cluster_id": asg.Cluster.ID, "resolved": a.Resolved, "aht_s": int(call.DurationS + 0.5),
		"region": call.Customer.Region, "device": cm.Device, "firmware": cm.Firmware, "sentiment_end": a.Sentiment.End,
		"incident": call.Incident, "phase": call.Phase, "source": "live", "st_end": st,
	})
	return nil
}

// clusterStep assigns, persists and emits cluster.updated.
func (p *Processor) clusterStep(ctx context.Context, rs *RunState, callID string, sig []float32, label string, resolved bool, st float64, solID *string) Assignment {
	asg := rs.Clusters.Assign(callID, sig, label, resolved, st)
	row := rs.Clusters.Snapshot(asg.Cluster.ID)
	logErr("persist cluster", p.Store.UpsertCluster(ctx, rs.Run, &row))
	logErr("set call cluster", p.Store.SetCallCluster(ctx, rs.Run, callID, row.ID))
	if solID != nil {
		logErr("set solution cluster", p.Store.SetSolutionCluster(ctx, rs.Run, *solID, row.ID))
	}
	p.publish("cluster.updated", "", events.M{
		"cluster_id": row.ID, "label": row.Label, "count": row.Count, "resolved_count": row.Resolved, "status": row.Status,
	})
	return asg
}

// CompleteTemplate "finishes" a precomputed background call in the current run (source batch).
func (p *Processor) CompleteTemplate(ctx context.Context, t *store.TemplateCall, call *dataset.Call) error {
	rs := p.State()
	run := rs.Run
	a := &t.Analysis
	st := t.StEnd
	agent := p.DS.Agent(call.AgentID)
	cm := CallModel(call, "day", "batch")
	cm.Topic, cm.Resolved, cm.ResolutionType = a.Topic, a.Resolved, a.ResolutionType
	cm.SentimentEnd = &a.Sentiment.End
	if err := p.Store.UpsertCall(ctx, run, cm); err != nil {
		return err
	}
	if err := p.Store.ReplaceSegments(ctx, run, call.ID, t.Segments); err != nil {
		return err
	}
	if err := p.Store.UpsertAnalysis(ctx, run, call.ID, a, t.LatencyMS, t.TokensIn, t.TokensOut); err != nil {
		return err
	}
	if err := p.Store.ReplaceCallChunks(ctx, run, call.ID, st, t.Chunks); err != nil {
		return err
	}
	var solID *string
	if t.SolEmbedding != nil {
		m := NewMasker(&call.Customer, a.PII)
		ma := m.Analysis(a)
		ht := int(call.DurationS)
		so := &model.Solution{
			ID: "sol-" + call.ID, SourceType: "call", SourceID: call.ID, Title: ma.IssueSignature,
			IssueSignature: ma.IssueSignature, Symptoms: ma.Symptoms, Steps: ma.ResolutionSteps,
			AgentName: model.Ptr(agent.Short), ResolvedST: st, HandleTimeS: &ht, Embedding: t.SolEmbedding,
		}
		if k := call.Truth.ClusterKey; k != "" {
			so.ClusterKey = &k
		}
		if err := p.Store.UpsertSolution(ctx, run, so); err != nil {
			return err
		}
		solID = &so.ID
	}
	asg := p.clusterStep(ctx, rs, call.ID, t.SigEmbedding, a.IssueSignature, a.Resolved, st, solID)
	p.maybeIncident(ctx, rs, asg.Cluster.ID, st)
	if p.needsRunbook(rs, asg.Cluster.ID) {
		// Background: do not stall the scenario clock.
		go p.draftRunbook(context.WithoutCancel(ctx), rs, asg.Cluster.ID)
	}
	p.publish("call.completed", call.ID, events.M{
		"topic": a.Topic, "cluster_id": asg.Cluster.ID, "resolved": a.Resolved, "aht_s": int(call.DurationS + 0.5),
		"region": call.Customer.Region, "device": call.Customer.Device, "firmware": call.Customer.Firmware,
		"sentiment_end": a.Sentiment.End, "incident": call.Incident, "phase": call.Phase, "source": "batch", "st_end": st,
	})
	if n := rs.Metrics.AddBatch(); n%10 == 0 {
		p.publish("metrics.snapshot", "", rs.Metrics.Snapshot())
	}
	return nil
}

// PrepareTemplate analyses, masks and embeds one background day call for the template.
func (p *Processor) PrepareTemplate(ctx context.Context, call *dataset.Call) (*store.TemplateCall, error) {
	segs := SegmentsFromTurns(call.Turns, nil)
	res, err := p.Analyze(ctx, segs, llm.Batch)
	if err != nil {
		return nil, err
	}
	agent := p.DS.Agent(call.AgentID)
	ix, err := p.MaskAndEmbed(ctx, call, segs, res.Analysis, agent.Short, call.StEnd())
	if err != nil {
		return nil, err
	}
	raw, _ := jsonMarshal(call)
	t := &store.TemplateCall{
		CallID: call.ID, StEnd: call.StEnd(), Call: raw, Analysis: *res.Analysis,
		LatencyMS: int(res.Latency.Milliseconds()), TokensIn: res.TokensIn, TokensOut: res.TokensOut,
		Segments: ix.Masked, SigEmbedding: ix.SigEmbedding, Chunks: ix.Chunks,
	}
	if ix.Solution != nil {
		t.SolEmbedding = ix.Solution.Embedding
	}
	return t, nil
}

// warnf logs without failing the caller.
func warnf(msg string, args ...any) { slog.Warn(fmt.Sprintf(msg, args...)) }
