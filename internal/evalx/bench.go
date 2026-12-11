package evalx

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"linka/internal/asr"
	"linka/internal/audio"
	"linka/internal/dataset"
	"linka/internal/llm"
	"linka/internal/pipeline"
)

// BenchReport is report/bench.json (contracts/api.md 1.1 measured.bench).
type BenchReport struct {
	CallsPerHour         float64 `json:"calls_per_hour"`
	AudioSPerGPUS        float64 `json:"audio_s_per_gpu_s"`
	GenTokensPerS        float64 `json:"gen_tokens_per_s"`
	IndexP50MS           int     `json:"index_p50_ms"`
	IndexP95MS           int     `json:"index_p95_ms"`
	HintFirstP50MS       int     `json:"hint_first_p50_ms"`
	Concurrency          int     `json:"concurrency"`
	MeasuredAt           string  `json:"measured_at"`
	CallsPerHourWithASR  float64 `json:"calls_per_hour_with_asr"`
	IndexSingleP50MS     int     `json:"index_single_p50_ms"`
	Calls                int     `json:"calls"`
	Failed               int     `json:"failed"`
	WallS                float64 `json:"wall_s"`
	AudioS               float64 `json:"audio_s"`
	AudioWallS           float64 `json:"audio_wall_s"`
	AvgCallDurationS     float64 `json:"avg_call_duration_s"`
	Model                string  `json:"model"`
	Note                 string  `json:"note"`
}

// Bench runs the after-call pipeline (analysis → mask → index embeddings, no DB writes) over
// n seed calls at full concurrency, ASR over the day audio, and hint lookups.
func (e *Evaluator) Bench(ctx context.Context, proc *pipeline.Processor, a *asr.Client, n, conc int) (*BenchReport, error) {
	var calls []dataset.Call
	err := dataset.ReadJSONL(filepath.Join(e.DS.Dir, "seed", "calls.jsonl.gz"), func(c *dataset.Call) error {
		if len(c.Turns) > 0 && len(calls) < n {
			calls = append(calls, *c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(calls) == 0 {
		return nil, fmt.Errorf("no seed calls with turns")
	}
	rep := &BenchReport{Concurrency: conc, Model: proc.LLM.Model, MeasuredAt: time.Now().Format(time.RFC3339),
		Note: "Syntetická data. Index = analýza + maskování + embeddingy (bez zápisu do DB) při plném souběhu."}

	// Single-call latency (idle card) on a few calls.
	var single []int
	for i := 0; i < min(3, len(calls)); i++ {
		t0 := time.Now()
		if err := benchOne(ctx, proc, &calls[i], llm.PostCall, nil); err == nil {
			single = append(single, int(time.Since(t0).Milliseconds()))
		}
	}
	rep.IndexSingleP50MS = pipeline.Percentile(single, 0.5)

	var tout atomic.Int64
	var failed atomic.Int64
	var mu sync.Mutex
	var lat []int
	var durSum float64
	work := make(chan *dataset.Call)
	var wg sync.WaitGroup
	start := time.Now()
	for range conc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range work {
				t0 := time.Now()
				if err := benchOne(ctx, proc, c, llm.PostCall, &tout); err != nil {
					failed.Add(1)
					slog.Error("bench call", "id", c.ID, "err", err)
					continue
				}
				mu.Lock()
				lat = append(lat, int(time.Since(t0).Milliseconds()))
				durSum += c.DurationS
				mu.Unlock()
			}
		}()
	}
	for i := range calls {
		work <- &calls[i]
	}
	close(work)
	wg.Wait()
	wall := time.Since(start).Seconds()
	ok := len(lat)
	rep.Calls, rep.Failed, rep.WallS = ok, int(failed.Load()), round3(wall)
	if ok > 0 {
		rep.CallsPerHour = math.Round(float64(ok) / wall * 3600)
		rep.GenTokensPerS = math.Round(float64(tout.Load()) / wall)
		rep.IndexP50MS, rep.IndexP95MS = pipeline.Percentile(lat, 0.5), pipeline.Percentile(lat, 0.95)
		rep.AvgCallDurationS = math.Round(durSum / float64(ok))
	}

	// ASR throughput over the day audio (all segments, concurrency 8).
	if a != nil {
		audioS, wallS, err := benchASR(ctx, e.DS, a)
		if err != nil {
			slog.Warn("bench asr", "err", err)
		} else if wallS > 0 {
			rep.AudioS, rep.AudioWallS = round3(audioS), round3(wallS)
			rep.AudioSPerGPUS = round3(audioS / wallS)
		}
	}
	if rep.CallsPerHour > 0 && rep.AudioSPerGPUS > 0 && rep.AvgCallDurationS > 0 {
		perCallH := 1/rep.CallsPerHour + rep.AvgCallDurationS/(rep.AudioSPerGPUS*3600)
		rep.CallsPerHourWithASR = math.Round(1 / perCallH)
	}

	// First hint latency: embed query + exact search, over eval queries.
	if rows, err := e.DS.ReadEvalHints(); err == nil {
		var hl []int
		for i, r := range rows {
			if i >= 50 {
				break
			}
			t0 := time.Now()
			v, err := e.Emb.EmbedQuery(ctx, r.Query)
			if err != nil {
				continue
			}
			if _, err := e.Store.SearchSolutions(ctx, 0, v, 12); err != nil {
				continue
			}
			hl = append(hl, int(time.Since(t0).Milliseconds()))
		}
		rep.HintFirstP50MS = pipeline.Percentile(hl, 0.5)
	}
	return rep, writeJSON(e.ReportDir, "bench.json", rep)
}

func benchOne(ctx context.Context, proc *pipeline.Processor, c *dataset.Call, prio llm.Priority, tout *atomic.Int64) error {
	segs := pipeline.SegmentsFromTurns(c.Turns, nil)
	res, err := proc.Analyze(ctx, segs, prio)
	if err != nil {
		return err
	}
	if tout != nil {
		tout.Add(int64(res.TokensOut))
	}
	_, err = proc.MaskAndEmbed(ctx, c, segs, res.Analysis, "", 0)
	return err
}

func benchASR(ctx context.Context, ds *dataset.Dataset, a *asr.Client) (audioS, wallS float64, err error) {
	var segs []audio.Segment
	for i := range ds.Day {
		c := &ds.Day[i]
		if c.Audio == nil {
			continue
		}
		p := ds.AudioPath(c.ID, ".wav")
		if _, err := os.Stat(p); err != nil {
			continue
		}
		s, _, err := audio.Cut(ctx, p, audio.DefaultParams)
		if err != nil {
			return 0, 0, err
		}
		segs = append(segs, s...)
	}
	if len(segs) == 0 {
		return 0, 0, fmt.Errorf("no day audio")
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].T1-segs[i].T0 > segs[j].T1-segs[j].T0 })
	work := make(chan audio.Segment)
	var wg sync.WaitGroup
	var firstErr atomic.Value
	start := time.Now()
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range work {
				if _, err := a.Transcribe(ctx, s.WAV); err != nil && firstErr.Load() == nil {
					firstErr.Store(err)
				}
			}
		}()
	}
	for _, s := range segs {
		audioS += s.T1 - s.T0
		work <- s
	}
	close(work)
	wg.Wait()
	if e := firstErr.Load(); e != nil {
		return 0, 0, e.(error)
	}
	return audioS, time.Since(start).Seconds(), nil
}
