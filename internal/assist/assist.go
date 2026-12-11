// Package assist produces live hints during a call (plan §7.2): no LLM in the hot path,
// query = last 60 customer words, exact vector search over resolved solutions.
package assist

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"linka/internal/config"
	"linka/internal/model"
)

// Searcher finds solution candidates (store.SearchSolutions).
type Searcher interface {
	SearchSolutions(ctx context.Context, run int64, q []float32, k int) ([]model.Solution, error)
}

// Embedder embeds a retrieval query.
type Embedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
}

// Publisher emits assist.hint.
type Publisher func(call string, data map[string]any)

// Weights of the score formula.
const (
	WRunbook      = 1.15
	WKB           = 1.10
	WCall         = 1.00
	ReplaceMargin = 0.05
	MaxCards      = 2
)

// Score = cos · w_src · w_rec, w_rec = 1 + 0.10 · exp(−age_min / 60).
func Score(s model.Solution, nowST float64) float64 {
	w := WCall
	switch s.SourceType {
	case "runbook":
		w = WRunbook
	case "kb":
		w = WKB
	}
	ageMin := math.Max(0, nowST-s.ResolvedST) / 60
	return s.Cos * w * (1 + 0.10*math.Exp(-ageMin/60))
}

type card struct {
	hintID, solutionID string
	score              float64
}

// Hinter tracks one live call.
type Hinter struct {
	Cfg     config.Assist
	Run     int64
	CallID  string
	Search  Searcher
	Emb     Embedder
	Publish Publisher
	SceneST func() float64
	Now     func() time.Time
	OnMS    func(ms int) // metrics hook

	mu      sync.Mutex
	words   []string
	lastAt  time.Time
	pending *time.Timer
	cards   []card
	seq     int
	closed  bool
}

// OnCustomerSegment feeds a customer segment; recomputation is throttled to min_interval_s.
func (h *Hinter) OnCustomerSegment(ctx context.Context, text string, segAt time.Time) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.words = append(h.words, strings.Fields(text)...)
	if len(h.words) < h.Cfg.MinWords {
		h.mu.Unlock()
		return
	}
	now := h.now()
	wait := time.Duration(h.Cfg.MinIntervalS*float64(time.Second)) - now.Sub(h.lastAt)
	if wait > 0 {
		if h.pending == nil {
			h.pending = time.AfterFunc(wait, func() {
				h.mu.Lock()
				h.pending = nil
				h.mu.Unlock()
				h.compute(ctx, segAt)
			})
		}
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	h.compute(ctx, segAt)
}

// Close stops pending recomputations.
func (h *Hinter) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.pending != nil {
		h.pending.Stop()
	}
}

func (h *Hinter) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Hinter) query() string {
	n := h.Cfg.WindowWords
	if n <= 0 {
		n = 60
	}
	w := h.words
	if len(w) > n {
		w = w[len(w)-n:]
	}
	return strings.Join(w, " ")
}

func (h *Hinter) compute(ctx context.Context, segAt time.Time) {
	h.mu.Lock()
	h.lastAt = h.now()
	q := h.query()
	h.mu.Unlock()

	v, err := h.Emb.EmbedQuery(ctx, q)
	if err != nil {
		slog.Error("hint embed", "err", err)
		return
	}
	cands, err := h.Search.SearchSolutions(ctx, h.Run, v, 12)
	if err != nil {
		slog.Error("hint search", "err", err)
		return
	}
	st := h.SceneST()
	var best *model.Solution
	bestScore := 0.0
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	shown := map[string]bool{}
	for _, c := range h.cards {
		shown[c.solutionID] = true
	}
	for i := range cands {
		c := cands[i]
		if c.SourceID == h.CallID || shown[c.ID] || len(c.Steps) == 0 {
			continue
		}
		if s := Score(c, st); s > bestScore {
			best, bestScore = &cands[i], s
		}
	}
	if best == nil || bestScore < h.Cfg.TauShow {
		return
	}
	var replaces *string
	if len(h.cards) >= MaxCards {
		low := 0
		for i, c := range h.cards {
			if c.score < h.cards[low].score {
				low = i
			}
		}
		if bestScore < h.cards[low].score+ReplaceMargin {
			return
		}
		id := h.cards[low].hintID
		replaces = &id
		h.cards = append(h.cards[:low], h.cards[low+1:]...)
	}
	h.seq++
	hintID := fmt.Sprintf("h-%s-%d", h.CallID, h.seq)
	h.cards = append(h.cards, card{hintID: hintID, solutionID: best.ID, score: bestScore})
	ms := int(h.now().Sub(segAt).Milliseconds())
	data := map[string]any{
		"hint_id": hintID, "solution_id": best.ID, "source": best.SourceType, "verified": best.Verified,
		"title": best.Title, "steps": best.Steps, "source_call": nil, "agent_name": nil, "age_s": nil,
		"score": math.Round(bestScore*1000) / 1000, "replaces": replaces, "ms": ms,
	}
	if best.SourceType == "call" {
		data["source_call"] = best.SourceID
		data["agent_name"] = best.AgentName
		data["age_s"] = int(math.Max(0, st-best.ResolvedST))
	}
	if best.SourceType == "runbook" {
		data["source_call"] = nil
	}
	h.Publish(h.CallID, data)
	if h.OnMS != nil {
		h.OnMS(ms)
	}
}
