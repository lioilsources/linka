// Package seed loads the dataset into run 0 (plan §7.0). Idempotent: finished items are skipped.
package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"linka/internal/dataset"
	"linka/internal/embed"
	"linka/internal/llm"
	"linka/internal/model"
	"linka/internal/pipeline"
	"linka/internal/store"
)

type Options struct {
	Limit          int  // max seed calls (0 = all)
	Workers        int  // concurrent LLM pipelines
	ForceKB        bool // re-embed KB
	ForceTemplates bool // recompute day template
	SkipDay        bool
	ReportDir      string
}

type Seeder struct {
	DS    *dataset.Dataset
	Store *store.Store
	Proc  *pipeline.Processor
	Emb   *embed.Client
	Opt   Options
}

// Run executes all seed steps.
func (s *Seeder) Run(ctx context.Context) error {
	st := s.Store
	brand := s.DS.Manifest.Brand
	if brand == "" {
		brand = "Jiskra Mobil"
	}
	if err := st.EnsureTenant(ctx, brand); err != nil {
		return err
	}
	if err := st.UpsertTaxonomy(ctx, s.DS.Taxonomy.Raw); err != nil {
		return fmt.Errorf("taxonomy: %w", err)
	}
	agents := make([]store.Agent, len(s.DS.Agents))
	for i, a := range s.DS.Agents {
		agents[i] = store.Agent{ID: a.ID, Name: a.Name, Short: a.Short, Team: a.Team, VoiceID: a.VoiceID}
	}
	if err := st.UpsertAgents(ctx, agents); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	slog.Info("seed: taxonomy and agents", "agents", len(agents))
	if err := s.history(ctx); err != nil {
		return err
	}
	if err := s.kb(ctx); err != nil {
		return err
	}
	if err := s.seedCalls(ctx); err != nil {
		return err
	}
	if err := s.knownClusters(ctx); err != nil {
		return err
	}
	if !s.Opt.SkipDay {
		if err := s.dayTemplate(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Seeder) history(ctx context.Context) error {
	var rows []store.HistoryRow
	err := dataset.ReadJSONL(filepath.Join(s.DS.Dir, "history", "calls.jsonl.gz"), func(h *dataset.HistoryCall) error {
		rows = append(rows, store.HistoryRow{ID: h.ID, Date: h.Date, TStart: h.TStart, DurationS: h.DurationS, AgentID: h.AgentID,
			Topic: h.Topic, Region: h.Region, Device: h.Device, Resolved: h.Resolved, Incident: h.Incident})
		return nil
	})
	if os.IsNotExist(err) {
		slog.Warn("seed: no history file")
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.Store.ReplaceHistory(ctx, rows); err != nil {
		return err
	}
	slog.Info("seed: history", "rows", len(rows))
	return nil
}

// kbChunks splits a KB article into paragraph chunks of ~700 chars, each prefixed by the title.
func kbChunks(d dataset.KBDoc) []model.Chunk {
	var chunks []model.Chunk
	head := d.Title
	if len(d.Steps) > 0 {
		chunks = append(chunks, model.Chunk{Kind: "steps", Text: head + "\nPostup: " + strings.Join(d.Steps, " ")})
	}
	var cur strings.Builder
	flush := func() {
		if strings.TrimSpace(cur.String()) != "" {
			chunks = append(chunks, model.Chunk{Kind: "body", Text: head + "\n" + strings.TrimSpace(cur.String())})
		}
		cur.Reset()
	}
	for _, para := range strings.Split(d.Body, "\n\n") {
		if cur.Len()+len(para) > 700 {
			flush()
		}
		cur.WriteString(para + "\n\n")
	}
	flush()
	return chunks
}

func (s *Seeder) kb(ctx context.Context) error {
	have, err := s.Store.KBDocIDs(ctx)
	if err != nil {
		return err
	}
	n := 0
	for _, d := range s.DS.KB {
		if have[d.ID] && !s.Opt.ForceKB {
			continue
		}
		if err := s.Store.UpsertKBDoc(ctx, 0, store.KBDoc{ID: d.ID, Title: d.Title, Topic: d.Topic, Audience: d.Audience,
			ClusterKeys: d.ClusterKeys, Steps: d.Steps, Body: d.Body}); err != nil {
			return fmt.Errorf("kb %s: %w", d.ID, err)
		}
		chunks := kbChunks(d)
		texts := make([]string, 0, len(chunks)+1)
		for _, c := range chunks {
			texts = append(texts, c.Text)
		}
		symptoms := []string{}
		for _, k := range d.ClusterKeys {
			if l := s.DS.Taxonomy.IssueLabel(k); l != k {
				symptoms = append(symptoms, l)
			}
		}
		texts = append(texts, model.SolutionText(d.Title, symptoms))
		vs, err := s.Emb.Embed(ctx, texts)
		if err != nil {
			return fmt.Errorf("kb %s embed: %w", d.ID, err)
		}
		for i := range chunks {
			chunks[i].Embedding = vs[i]
		}
		if err := s.Store.ReplaceKBChunks(ctx, 0, d.ID, d.Audience, d.Title, -1e6, chunks); err != nil {
			return err
		}
		if len(d.Steps) > 0 {
			so := &model.Solution{ID: "sol-" + d.ID, SourceType: "kb", SourceID: d.ID, Title: d.Title, IssueSignature: d.Title,
				Symptoms: symptoms, Steps: d.Steps, ResolvedST: -1e6, Verified: true, Public: d.Audience == "public", Embedding: vs[len(chunks)]}
			if len(d.ClusterKeys) > 0 {
				so.ClusterKey = &d.ClusterKeys[0]
			}
			if err := s.Store.UpsertSolution(ctx, 0, so); err != nil {
				return err
			}
		}
		n++
	}
	slog.Info("seed: kb", "docs", len(s.DS.KB), "embedded", n)
	return nil
}

// ResolvedST converts a historic date + time into scenario seconds relative to day D (negative).
func ResolvedST(date, day string, tEnd float64) float64 {
	d, err1 := time.Parse("2006-01-02", date)
	D, err2 := time.Parse("2006-01-02", day)
	if err1 != nil || err2 != nil {
		return -86400
	}
	return D.Sub(d).Hours()/24*-86400 + tEnd
}

func (s *Seeder) day() string {
	if s.DS.Scenario.Day != "" {
		return s.DS.Scenario.Day
	}
	return s.DS.Manifest.Day
}

type seedEval struct {
	N             int     `json:"n"`
	TopicMatch    float64 `json:"topic_match"`
	ResolvedMatch float64 `json:"resolved_match"`
	Failed        int     `json:"failed"`
	WallS         float64 `json:"wall_s"`
	TokensIn      int64   `json:"tokens_in"`
	TokensOut     int64   `json:"tokens_out"`
	CallsPerH     float64 `json:"calls_per_h"`
	Model         string  `json:"model"`
	Created       string  `json:"created"`
}

func (s *Seeder) seedCalls(ctx context.Context) error {
	done, err := s.Store.AnalyzedIDs(ctx, 0)
	if err != nil {
		return err
	}
	var todo []dataset.Call
	total, noTurns := 0, 0
	err = dataset.ReadJSONL(filepath.Join(s.DS.Dir, "seed", "calls.jsonl.gz"), func(c *dataset.Call) error {
		total++
		if s.Opt.Limit > 0 && total > s.Opt.Limit {
			return nil
		}
		if len(c.Turns) == 0 {
			noTurns++
			return nil
		}
		if !done[c.ID] {
			todo = append(todo, *c)
		}
		return nil
	})
	if os.IsNotExist(err) {
		slog.Warn("seed: no seed calls file")
		return nil
	}
	if err != nil {
		return err
	}
	slog.Info("seed: calls", "total", total, "todo", len(todo), "skipped_without_turns", noTurns)
	if len(todo) == 0 {
		return nil
	}
	day := s.day()
	var ok, failed, topicOK, resolvedOK atomic.Int64
	var tin, tout atomic.Int64
	start := time.Now()
	work := make(chan *dataset.Call)
	var wg sync.WaitGroup
	workers := max(1, s.Opt.Workers)
	var firstErr atomic.Value
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range work {
				if err := s.oneSeed(ctx, c, day, &tin, &tout, &topicOK, &resolvedOK); err != nil {
					n := failed.Add(1)
					slog.Error("seed call", "id", c.ID, "err", err)
					if firstErr.Load() == nil {
						firstErr.Store(err)
					}
					if n > 20 && n*5 > ok.Load() {
						continue
					}
					continue
				}
				if n := ok.Add(1); n%25 == 0 {
					el := time.Since(start).Seconds()
					slog.Info("seed progress", "done", n, "of", len(todo), "calls_per_h", int(float64(n)/el*3600), "failed", failed.Load())
				}
			}
		}()
	}
	for i := range todo {
		// Abort early when most calls fail (MODEL_NOTES: watch the error share in the first minutes).
		if f := failed.Load(); f >= 10 && f > ok.Load() {
			close(work)
			wg.Wait()
			return fmt.Errorf("seed aborted: %d failures, %d ok; first error: %v", f, ok.Load(), firstErr.Load())
		}
		select {
		case work <- &todo[i]:
		case <-ctx.Done():
			close(work)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(work)
	wg.Wait()
	el := time.Since(start).Seconds()
	n := ok.Load()
	ev := seedEval{N: int(n), Failed: int(failed.Load()), WallS: el, TokensIn: tin.Load(), TokensOut: tout.Load(),
		Model: s.Proc.LLM.Model, Created: time.Now().Format(time.RFC3339)}
	if n > 0 {
		ev.TopicMatch = float64(topicOK.Load()) / float64(n)
		ev.ResolvedMatch = float64(resolvedOK.Load()) / float64(n)
		ev.CallsPerH = float64(n) / el * 3600
	}
	slog.Info("seed: calls done", "ok", n, "failed", ev.Failed, "topic_match", ev.TopicMatch, "resolved_match", ev.ResolvedMatch)
	return writeReport(s.Opt.ReportDir, "seed_eval.json", ev)
}

// maxTemplateFailures is the number of day calls (of ~314) that may be missing without failing the seed.
const maxTemplateFailures = 6

func (s *Seeder) oneSeed(ctx context.Context, c *dataset.Call, day string, tin, tout, topicOK, resolvedOK *atomic.Int64) error {
	segs := pipeline.SegmentsFromTurns(c.Turns, nil)
	res, err := s.Proc.Analyze(ctx, segs, llm.Batch)
	if err != nil {
		return err
	}
	tin.Add(int64(res.TokensIn))
	tout.Add(int64(res.TokensOut))
	a := res.Analysis
	if a.Topic == c.Topic {
		topicOK.Add(1)
	}
	if a.Resolved == c.Resolved {
		resolvedOK.Add(1)
	}
	st := ResolvedST(c.Date, day, c.StEnd())
	ix, err := s.Proc.MaskAndEmbed(ctx, c, segs, a, s.DS.Agent(c.AgentID).Short, st)
	if err != nil {
		return err
	}
	cm := pipeline.CallModel(c, "seed", "batch")
	cm.StEnd = st
	cm.SentimentEnd = &a.Sentiment.End
	if err := s.Store.UpsertCall(ctx, 0, cm); err != nil {
		return err
	}
	return s.Proc.SaveIndexed(ctx, 0, c.ID, st, a, int(res.Latency.Milliseconds()), res.TokensIn, res.TokensOut, ix)
}

// knownClusters builds run-0 clusters from seed calls grouped by truth.cluster_key (centroid of
// the analysed, masked issue signatures).
func (s *Seeder) knownClusters(ctx context.Context) error {
	rows, err := s.Store.DB.Query(ctx, `SELECT c.id, c.truth->>'cluster_key', a.body->>'issue_signature' || COALESCE('; příčina: ' || NULLIF(btrim(a.body->>'root_cause'), ''), ''), c.st_end
		FROM calls c JOIN analyses a ON a.tenant_id=c.tenant_id AND a.run_id=c.run_id AND a.call_id=c.id
		WHERE c.tenant_id=$1 AND c.run_id=0 AND c.kind='seed'`, s.Store.Tenant)
	if err != nil {
		return err
	}
	type item struct{ id, key, sig string }
	var items []item
	for rows.Next() {
		var it item
		var key *string
		var st *float32
		if err := rows.Scan(&it.id, &key, &it.sig, &st); err != nil {
			rows.Close()
			return err
		}
		if key != nil && *key != "" {
			it.key = *key
			items = append(items, it)
		}
	}
	rows.Close()
	if len(items) == 0 {
		return nil
	}
	texts := make([]string, len(items))
	for i, it := range items {
		texts[i] = it.sig
	}
	vs, err := s.Emb.Embed(ctx, texts)
	if err != nil {
		return err
	}
	sums := map[string][]float32{}
	counts := map[string]int{}
	var order []string
	for i, it := range items {
		if sums[it.key] == nil {
			sums[it.key] = make([]float32, len(vs[i]))
			order = append(order, it.key)
		}
		for j, x := range vs[i] {
			sums[it.key][j] += x
		}
		counts[it.key]++
	}
	if err := s.Store.DeleteClusters(ctx, 0); err != nil {
		return err
	}
	for _, k := range order {
		key := k
		zero := 0.0
		row := &store.ClusterRow{ID: ClusterID(k), Label: s.DS.Taxonomy.IssueLabel(k), Status: "known", ClusterKey: &key,
			Centroid: embed.Normalize(sums[k]), N: counts[k], CreatedST: &zero}
		if err := s.Store.UpsertCluster(ctx, 0, row); err != nil {
			return err
		}
	}
	slog.Info("seed: known clusters", "n", len(order))
	return nil
}

// ClusterID maps a truth key to a stable cluster id (cl-internet_porucha-restart).
func ClusterID(key string) string { return "cl-" + strings.ReplaceAll(key, "/", "-") }

func (s *Seeder) dayTemplate(ctx context.Context) error {
	have, err := s.Store.TemplateIDs(ctx)
	if err != nil {
		return err
	}
	var todo []*dataset.Call
	noTurns := 0
	for i := range s.DS.Day {
		c := &s.DS.Day[i]
		if c.Audio != nil || c.Hero != nil {
			continue // audio and hero calls run fully live
		}
		if have[c.ID] && !s.Opt.ForceTemplates {
			continue
		}
		if len(c.Turns) == 0 {
			noTurns++
			continue
		}
		todo = append(todo, c)
	}
	slog.Info("seed: day template", "day_calls", len(s.DS.Day), "todo", len(todo), "skipped_without_turns", noTurns)
	work := make(chan *dataset.Call)
	var wg sync.WaitGroup
	var ok, failed atomic.Int64
	for range max(1, s.Opt.Workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range work {
				t, err := s.Proc.PrepareTemplate(ctx, c)
				if err == nil {
					err = s.Store.UpsertTemplate(ctx, t)
				}
				if err != nil {
					failed.Add(1)
					slog.Error("day template", "id", c.ID, "err", err)
					continue
				}
				if n := ok.Add(1); n%25 == 0 {
					slog.Info("day template progress", "done", n, "of", len(todo))
				}
			}
		}()
	}
	for _, c := range todo {
		if f := failed.Load(); f >= 10 && f > ok.Load() {
			break
		}
		work <- c
	}
	close(work)
	wg.Wait()
	slog.Info("seed: day template done", "ok", ok.Load(), "failed", failed.Load())
	// A few missing background calls do not matter; a rerun retries them.
	if f := failed.Load(); f > maxTemplateFailures {
		return fmt.Errorf("day template: %d failed", f)
	}
	return nil
}

func writeReport(dir, name string, v any) error {
	if dir == "" {
		dir = "report"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o644)
}
