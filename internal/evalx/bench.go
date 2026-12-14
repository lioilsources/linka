package evalx

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"linka/internal/asr"
	"linka/internal/audio"
	"linka/internal/dataset"
	"linka/internal/llm"
	"linka/internal/pipeline"
)

// BenchReport is report/bench.json (contracts/api.md 1.1 measured.bench).
type BenchReport struct {
	CallsPerHour        float64 `json:"calls_per_hour"`
	AudioSPerGPUS       float64 `json:"audio_s_per_gpu_s"`
	GenTokensPerS       float64 `json:"gen_tokens_per_s"`
	IndexP50MS          int     `json:"index_p50_ms"`
	IndexP95MS          int     `json:"index_p95_ms"`
	HintFirstP50MS      int     `json:"hint_first_p50_ms"`
	Concurrency         int     `json:"concurrency"`
	MeasuredAt          string  `json:"measured_at"`
	CallsPerHourWithASR float64 `json:"calls_per_hour_with_asr"`
	IndexSingleP50MS    int     `json:"index_single_p50_ms"`
	Calls               int     `json:"calls"`
	Failed              int     `json:"failed"`
	WallS               float64 `json:"wall_s"`
	AudioS              float64 `json:"audio_s"`
	AudioWallS          float64 `json:"audio_wall_s"`
	ASRWER              float64 `json:"asr_wer"`
	ASRWERCalls         int     `json:"asr_wer_calls"`
	AvgCallDurationS    float64 `json:"avg_call_duration_s"`
	Model               string  `json:"model"`
	Note                string  `json:"note"`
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
		audioS, wallS, wer, werCalls, err := benchASR(ctx, e.DS, a)
		if err != nil {
			slog.Warn("bench asr", "err", err)
		} else if wallS > 0 {
			rep.AudioS, rep.AudioWallS = round3(audioS), round3(wallS)
			rep.AudioSPerGPUS = round3(audioS / wallS)
			rep.ASRWER, rep.ASRWERCalls = round3(wer), werCalls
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

func benchASR(ctx context.Context, ds *dataset.Dataset, a *asr.Client) (audioS, wallS, wer float64, werCalls int, err error) {
	type job struct {
		call int
		seg  audio.Segment
	}
	var jobs []job
	var refs []string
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
			return 0, 0, 0, 0, err
		}
		var ref []string
		for _, t := range c.Turns {
			ref = append(ref, t.Text)
		}
		for _, g := range s {
			jobs = append(jobs, job{len(refs), g})
		}
		refs = append(refs, strings.Join(ref, " "))
	}
	if len(jobs) == 0 {
		return 0, 0, 0, 0, fmt.Errorf("no day audio")
	}
	hyp := make([]map[float64]string, len(refs))
	for i := range hyp {
		hyp[i] = map[float64]string{}
	}
	order := append([]job(nil), jobs...)
	sort.Slice(order, func(i, j int) bool { return order[i].seg.T1-order[i].seg.T0 > order[j].seg.T1-order[j].seg.T0 })
	work := make(chan job)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr atomic.Value
	start := time.Now()
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range work {
				text, err := a.Transcribe(ctx, j.seg.WAV)
				if err != nil {
					if firstErr.Load() == nil {
						firstErr.Store(err)
					}
					continue
				}
				mu.Lock()
				hyp[j.call][j.seg.T0] = text
				mu.Unlock()
			}
		}()
	}
	for _, j := range order {
		audioS += j.seg.T1 - j.seg.T0
		work <- j
	}
	close(work)
	wg.Wait()
	if e := firstErr.Load(); e != nil {
		return 0, 0, 0, 0, e.(error)
	}
	wallS = time.Since(start).Seconds()
	// WER over all calls with a reference script: segments in time order vs the written turns.
	var errs, words int
	for i, ref := range refs {
		var t0s []float64
		for t := range hyp[i] {
			t0s = append(t0s, t)
		}
		sort.Float64s(t0s)
		var parts []string
		for _, t := range t0s {
			parts = append(parts, hyp[i][t])
		}
		r := WERWords(ref)
		if len(r) == 0 {
			continue
		}
		errs += editDistance(r, WERWords(strings.Join(parts, " ")))
		words += len(r)
		werCalls++
	}
	if words > 0 {
		wer = float64(errs) / float64(words)
	}
	return audioS, wallS, wer, werCalls, nil
}

// WERWords lowercases and splits text into words of letters and digits (punctuation dropped).
func WERWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// editDistance is the word-level Levenshtein distance (substitutions + insertions + deletions).
func editDistance(a, b []string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			d := prev[j-1]
			if a[i-1] != b[j-1] {
				d = 1 + min(prev[j-1], prev[j], cur[j-1])
			}
			cur[j] = min(d, prev[j]+1, cur[j-1]+1)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
