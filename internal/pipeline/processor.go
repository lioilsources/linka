// Package pipeline turns a finished call into knowledge (plan §7.1, §7.4):
// analysis → mask → index → cluster → incident/runbook → call.completed.
package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"linka/internal/config"
	"linka/internal/dataset"
	"linka/internal/embed"
	"linka/internal/events"
	"linka/internal/llm"
	"linka/internal/model"
	"linka/internal/store"
)

// Processor is shared by serve (live + day template completion) and seed (batch).
type Processor struct {
	Cfg      *config.Config
	Store    *store.Store
	LLM      *llm.Client
	Emb      *embed.Client
	Bus      *events.Bus // nil in batch commands
	DS       *dataset.Dataset
	TopicIDs []string
	// BatchJSONObject uses json_object + validation for batch analysis (INVENTORY: json_schema −40 % in batch).
	BatchJSONObject bool
	Now             func() time.Time

	schema json.RawMessage

	mu  sync.Mutex
	run *RunState
}

func NewProcessor(cfg *config.Config, st *store.Store, l *llm.Client, e *embed.Client, bus *events.Bus, ds *dataset.Dataset) *Processor {
	p := &Processor{Cfg: cfg, Store: st, LLM: l, Emb: e, Bus: bus, DS: ds, schema: AnalysisSchema(), Now: time.Now}
	if ds != nil && ds.Taxonomy != nil {
		p.TopicIDs = ds.Taxonomy.TopicIDs()
	}
	if len(p.TopicIDs) == 0 {
		p.TopicIDs = []string{"vyuctovani", "tarif", "roaming", "sim_esim", "prenos_cisla", "internet_porucha",
			"sit_pokryti", "tv", "zarizeni_reklamace", "smlouva_vypoved", "upominky_blokace", "ostatni"}
	}
	return p
}

// RunState is the mutable per-run state (reset = new RunState).
type RunState struct {
	Run      int64
	Clusters *Clusterer
	Metrics  *Metrics

	mu          sync.Mutex
	runbookSeq  int
	incidentSeq int
	drafting    map[string]bool // cluster id → drafting in progress
}

// SetRun installs fresh per-run state, loading the run's clusters from the DB.
func (p *Processor) SetRun(ctx context.Context, run int64) error {
	rows, err := p.Store.Clusters(ctx, run)
	if err != nil {
		return fmt.Errorf("load clusters: %w", err)
	}
	rs := &RunState{Run: run, Clusters: NewClusterer(p.Cfg.Cluster.TauCluster, rows), Metrics: &Metrics{}, drafting: map[string]bool{}}
	p.mu.Lock()
	p.run = rs
	p.mu.Unlock()
	return nil
}

// State returns the current run state.
func (p *Processor) State() *RunState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.run
}

func (p *Processor) publish(typ, call string, data any) {
	if p.Bus != nil {
		p.Bus.Publish(typ, call, data)
	}
}

// SegmentsFromTurns builds a transcript with estimated times (text-only calls) or real
// times from turns.json when given.
func SegmentsFromTurns(turns []dataset.Turn, times []dataset.TurnTimes) []model.Segment {
	segs := make([]model.Segment, len(turns))
	t := 0.6
	for i, tr := range turns {
		words := len(strings.Fields(tr.Text))
		d := math.Max(1.2, float64(words)/2.6)
		g := model.Segment{Seq: i + 1, Speaker: tr.Speaker, T0: round2(t), T1: round2(t + d), Text: tr.Text}
		if i < len(times) {
			g.T0, g.T1 = times[i].T0, times[i].T1
		}
		segs[i] = g
		t += d + 0.4
	}
	return segs
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// Indexed is the output of mask + index (also stored in the day template).
type Indexed struct {
	Masked       []model.Segment
	MaskedA      *model.Analysis
	Chunks       []model.Chunk
	SigEmbedding []float32
	Solution     *model.Solution
}

// MaskAndEmbed masks the call and computes all embeddings (no DB writes).
func (p *Processor) MaskAndEmbed(ctx context.Context, call *dataset.Call, segs []model.Segment, a *model.Analysis, agentShort string, st float64) (*Indexed, error) {
	m := NewMasker(&call.Customer, a.PII)
	out := &Indexed{Masked: m.Segments(segs), MaskedA: m.Analysis(a)}
	ma := out.MaskedA
	out.Chunks = BuildChunks(out.Masked, ma)
	texts := make([]string, 0, len(out.Chunks)+2)
	for _, c := range out.Chunks {
		texts = append(texts, c.Text)
	}
	texts = append(texts, ClusterText(ma))
	hasSol := a.Resolved && len(ma.ResolutionSteps) > 0
	if hasSol {
		texts = append(texts, model.SolutionText(ma.IssueSignature, ma.Symptoms))
	}
	vs, err := p.Emb.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("embed chunks: %w", err)
	}
	for i := range out.Chunks {
		out.Chunks[i].Embedding = vs[i]
	}
	out.SigEmbedding = vs[len(out.Chunks)]
	if hasSol {
		ht := int(call.DurationS)
		key := call.Truth.ClusterKey
		out.Solution = &model.Solution{
			ID: "sol-" + call.ID, SourceType: "call", SourceID: call.ID, Title: ma.IssueSignature,
			IssueSignature: ma.IssueSignature, Symptoms: ma.Symptoms, Steps: ma.ResolutionSteps,
			AgentName: model.Ptr(agentShort), ResolvedST: st, HandleTimeS: &ht, Verified: false,
			Embedding: vs[len(out.Chunks)+1],
		}
		if key != "" {
			out.Solution.ClusterKey = &key
		}
	}
	return out, nil
}

// ClusterText is what clusters compare: the reported symptom plus the root cause, so that a new
// incident with familiar symptoms (e.g. "no internet, modem blinks") still forms its own cluster.
// Hints use the solution text (symptoms only) instead.
func ClusterText(a *model.Analysis) string {
	if a.RootCause != nil && strings.TrimSpace(*a.RootCause) != "" {
		return a.IssueSignature + "; příčina: " + strings.TrimSpace(*a.RootCause)
	}
	return a.IssueSignature
}

// BuildChunks: one summary document plus windows of 6 turns overlapping by 1 (plan §7.1).
func BuildChunks(masked []model.Segment, a *model.Analysis) []model.Chunk {
	var sb strings.Builder
	sb.WriteString(a.Summary)
	sb.WriteString("\nProblém: " + a.IssueSignature)
	if len(a.Symptoms) > 0 {
		sb.WriteString("\nPříznaky: " + strings.Join(a.Symptoms, "; "))
	}
	if len(a.ResolutionSteps) > 0 {
		sb.WriteString("\nKroky: " + strings.Join(a.ResolutionSteps, " "))
	}
	if a.Resolved {
		sb.WriteString("\nVyřešeno.")
	} else {
		sb.WriteString("\nNevyřešeno.")
	}
	chunks := []model.Chunk{{Kind: "summary", Text: sb.String()}}
	if len(masked) > 0 {
		chunks[0].SeqFrom, chunks[0].SeqTo = masked[0].Seq, masked[len(masked)-1].Seq
	}
	const win, step = 6, 5
	for i := 0; i < len(masked); i += step {
		j := min(i+win, len(masked))
		var w strings.Builder
		for _, g := range masked[i:j] {
			who := "Zákazník"
			if g.Speaker == "agent" {
				who = "Operátor"
			}
			fmt.Fprintf(&w, "[s%d] %s: %s\n", g.Seq, who, g.MaskedText)
		}
		chunks = append(chunks, model.Chunk{Kind: "window", SeqFrom: masked[i].Seq, SeqTo: masked[j-1].Seq, Text: strings.TrimSpace(w.String())})
		if j == len(masked) {
			break
		}
	}
	return chunks
}

// SaveIndexed writes segments (masked), analysis, chunks and the solution of a call.
func (p *Processor) SaveIndexed(ctx context.Context, run int64, callID string, st float64, a *model.Analysis, lat, tin, tout int, ix *Indexed) error {
	if err := p.Store.ReplaceSegments(ctx, run, callID, ix.Masked); err != nil {
		return fmt.Errorf("segments: %w", err)
	}
	if err := p.Store.UpsertAnalysis(ctx, run, callID, a, lat, tin, tout); err != nil {
		return fmt.Errorf("analysis: %w", err)
	}
	if err := p.Store.ReplaceCallChunks(ctx, run, callID, st, ix.Chunks); err != nil {
		return fmt.Errorf("chunks: %w", err)
	}
	if ix.Solution != nil {
		if err := p.Store.UpsertSolution(ctx, run, ix.Solution); err != nil {
			return err
		}
	}
	return nil
}

// CallModel converts a dataset call into a stored call row.
func CallModel(c *dataset.Call, kind, source string) *model.Call {
	cust, _ := json.Marshal(c.Customer)
	truth, _ := json.Marshal(c.Truth)
	return &model.Call{
		ID: c.ID, Date: c.Date, TStart: c.TStart, DurationS: c.DurationS, AgentID: c.AgentID, Topic: c.Topic,
		Region: c.Customer.Region, Device: c.Customer.Device, Firmware: c.Customer.Firmware, Tariff: c.Customer.Tariff,
		Resolved: c.Resolved, ResolutionType: c.ResolutionType, Incident: c.Incident, Phase: c.Phase,
		Kind: kind, Source: source, Hero: c.Hero, Customer: cust, Truth: truth, Questions: c.Questions,
		HasAudio: c.Audio != nil, StEnd: c.StEnd(),
	}
}

// Metrics collects measured latencies of the current run (metrics.snapshot).
type Metrics struct {
	mu             sync.Mutex
	ProcessedLive  int
	ProcessedBatch int
	IndexMS        []int
	HintMS         []int
}

func (m *Metrics) AddIndex(ms int) {
	m.mu.Lock()
	m.ProcessedLive++
	m.IndexMS = append(m.IndexMS, ms)
	m.mu.Unlock()
}

func (m *Metrics) AddBatch() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ProcessedBatch++
	return m.ProcessedBatch
}

func (m *Metrics) AddHint(ms int) {
	m.mu.Lock()
	m.HintMS = append(m.HintMS, ms)
	m.mu.Unlock()
}

// Snapshot returns the metrics.snapshot payload.
func (m *Metrics) Snapshot() events.M {
	m.mu.Lock()
	defer m.mu.Unlock()
	return events.M{
		"processed_live": m.ProcessedLive, "processed_batch": m.ProcessedBatch,
		"index_p50_ms": Percentile(m.IndexMS, 0.5), "index_p95_ms": Percentile(m.IndexMS, 0.95),
		"hint_p50_ms": Percentile(m.HintMS, 0.5),
	}
}

// Percentile (nearest rank) of ints; 0 when empty.
func Percentile(v []int, p float64) int {
	if len(v) == 0 {
		return 0
	}
	s := append([]int(nil), v...)
	sort.Ints(s)
	i := int(math.Ceil(p*float64(len(s)))) - 1
	return s[max(0, min(i, len(s)-1))]
}

func logErr(msg string, err error, args ...any) {
	if err != nil {
		slog.Error(msg, append(args, "err", err)...)
	}
}
