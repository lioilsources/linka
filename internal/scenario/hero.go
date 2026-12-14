package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"linka/internal/asr"
	"linka/internal/assist"
	"linka/internal/audio"
	"linka/internal/config"
	"linka/internal/dataset"
	"linka/internal/events"
	"linka/internal/llm"
	"linka/internal/model"
	"linka/internal/pipeline"
	"linka/internal/store"
)

// Hero plays a call with audio in real time: cut → ASR when each segment ends → hints →
// call.ended → after-call pipeline (plan §7.1).
type Hero struct {
	Cfg   *config.Config
	DS    *dataset.Dataset
	Bus   *events.Bus
	Proc  *pipeline.Processor
	Store *store.Store
	ASR   *asr.Client
	LLM   *llm.Client
	Now   func() time.Time

	mu   sync.Mutex
	cuts map[string]*cutResult
}

type cutResult struct {
	segs []audio.Segment
	dur  float64
}

// Precut cuts all hero/audio calls ahead of time (ffmpeg); errors are logged.
func (h *Hero) Precut(ctx context.Context) {
	for i := range h.DS.Day {
		c := &h.DS.Day[i]
		if c.Audio == nil {
			continue
		}
		if _, err := h.cut(ctx, c); err != nil {
			slog.Warn("precut", "call", c.ID, "err", err)
		}
	}
}

func (h *Hero) cut(ctx context.Context, c *dataset.Call) (*cutResult, error) {
	h.mu.Lock()
	if h.cuts == nil {
		h.cuts = map[string]*cutResult{}
	}
	if r, ok := h.cuts[c.ID]; ok {
		h.mu.Unlock()
		return r, nil
	}
	h.mu.Unlock()
	path := h.DS.AudioPath(c.ID, ".wav")
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	params := audio.DefaultParams
	if h.Cfg.Audio.NoiseDB != 0 {
		params.NoiseDB = h.Cfg.Audio.NoiseDB
	}
	if h.Cfg.Audio.MinSilS > 0 {
		params.MinSilS = h.Cfg.Audio.MinSilS
	}
	segs, dur, err := audio.Cut(ctx, path, params)
	if err != nil {
		return nil, err
	}
	r := &cutResult{segs: segs, dur: dur}
	h.mu.Lock()
	h.cuts[c.ID] = r
	h.mu.Unlock()
	slog.Info("cut audio", "call", c.ID, "segments", len(segs), "duration_s", dur)
	return r, nil
}

func (h *Hero) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Play runs the call; it returns after the after-call pipeline finished.
func (h *Hero) Play(ctx context.Context, call *dataset.Call) error {
	agent := h.DS.Agent(call.AgentID)
	cut, cutErr := h.cut(ctx, call)
	var audioRef any
	if cutErr == nil {
		audioRef = events.M{"mp3": "/audio/" + call.ID + ".mp3", "peaks": "/audio/" + call.ID + ".peaks.json"}
	} else {
		slog.Warn("hero call without audio, using transcript timing", "call", call.ID, "err", cutErr)
	}
	run := h.Proc.State().Run
	h.Bus.Publish("call.started", call.ID, events.M{
		"agent":    events.M{"id": agent.ID, "name": agent.Name, "short": agent.Short},
		"customer": call.Customer.Public(), "hero": call.Hero, "audio": audioRef, "topic_hint": nil,
	})
	start := h.now()
	cm := pipeline.CallModel(call, "live", "live")
	if err := h.Store.UpsertCall(ctx, run, cm); err != nil {
		slog.Error("insert live call", "err", err)
	}
	h.Bus.Publish("pipeline.stage", call.ID, events.M{"stage": "asr", "status": "start", "ms": 0, "tokens_in": 0, "tokens_out": 0})

	rs := h.Proc.State()
	hinter := &assist.Hinter{
		Cfg: h.Cfg.Assist, Run: run, CallID: call.ID, Search: h.Store, Emb: h.Proc.Emb,
		Publish: func(c string, d map[string]any) { h.Bus.Publish("assist.hint", c, d) },
		SceneST: func() float64 { st, _ := h.Bus.Scene(); return st },
		OnMS:    rs.Metrics.AddHint,
	}
	defer hinter.Close()

	var (
		mu    sync.Mutex
		segs  []model.Segment
		seq   int
		asrMS []int
		wg    sync.WaitGroup
	)
	emit := func(speaker string, t0, t1 float64, text string, ms int) {
		mu.Lock()
		seq++
		g := model.Segment{Seq: seq, Speaker: speaker, T0: t0, T1: t1, Text: text, ASRMS: ms}
		segs = append(segs, g)
		asrMS = append(asrMS, ms)
		mu.Unlock()
		h.Bus.Publish("transcript.segment", call.ID, events.M{"seq": g.Seq, "speaker": speaker, "t0": t0, "t1": t1, "text": text, "asr_ms": ms})
		if err := h.Store.UpsertSegment(ctx, run, call.ID, g); err != nil {
			slog.Error("store segment", "err", err)
		}
		if speaker == "customer" {
			go hinter.OnCustomerSegment(ctx, text, h.now())
		}
	}
	waitUntil := func(t float64) bool {
		d := start.Add(time.Duration(t * float64(time.Second))).Sub(h.now())
		if d <= 0 {
			return ctx.Err() == nil
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}

	liveCtx, stopLive := context.WithCancel(ctx)
	go h.liveState(liveCtx, call.ID, func() []model.Segment {
		mu.Lock()
		defer mu.Unlock()
		return append([]model.Segment(nil), segs...)
	})

	duration := call.DurationS
	if cut != nil {
		duration = cut.dur
		order := append([]audio.Segment(nil), cut.segs...)
		sort.SliceStable(order, func(i, j int) bool { return order[i].T1 < order[j].T1 })
		// ASR results must be emitted in segment-end order: each waits for its predecessor.
		prev := make(chan struct{})
		close(prev)
		for _, s := range order {
			if !waitUntil(s.T1) {
				stopLive()
				return ctx.Err()
			}
			done := make(chan struct{})
			wg.Add(1)
			go func(s audio.Segment, prev <-chan struct{}, done chan<- struct{}) {
				defer wg.Done()
				defer close(done)
				t := time.Now()
				text, err := h.ASR.Transcribe(ctx, s.WAV)
				ms := int(time.Since(t).Milliseconds())
				<-prev
				if err != nil {
					slog.Error("asr segment", "call", call.ID, "t0", s.T0, "err", err)
					return
				}
				if text == "" {
					return
				}
				emit(s.Speaker, s.T0, s.T1, text, ms)
			}(s, prev, done)
			prev = done
		}
	} else {
		times, _ := h.DS.TurnTimes(call.ID)
		for _, g := range pipeline.SegmentsFromTurns(call.Turns, times) {
			if !waitUntil(g.T1) {
				stopLive()
				return ctx.Err()
			}
			emit(g.Speaker, g.T0, g.T1, g.Text, 0)
		}
		if n := len(call.Turns); n > 0 {
			segsT := pipeline.SegmentsFromTurns(call.Turns, times)
			duration = max(duration, segsT[n-1].T1+0.5)
		}
	}
	if !waitUntil(duration) {
		stopLive()
		return ctx.Err()
	}
	wg.Wait()
	stopLive()
	endedAt := h.now()
	mu.Lock()
	final := append([]model.Segment(nil), segs...)
	p50 := pipeline.Percentile(asrMS, 0.5)
	mu.Unlock()
	h.Bus.Publish("pipeline.stage", call.ID, events.M{"stage": "asr", "status": "done", "ms": p50, "tokens_in": 0, "tokens_out": 0})
	h.Bus.Publish("call.ended", call.ID, events.M{"duration_s": round2(duration)})
	if len(final) == 0 {
		return fmt.Errorf("no transcript for %s", call.ID)
	}
	return h.Proc.PostCall(ctx, call, final, endedAt)
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }

var liveStateSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["topic","issue_signature","sentiment"],
 "properties":{"topic":{"type":"string","maxLength":40},"issue_signature":{"type":"string","maxLength":120},
 "sentiment":{"type":"integer","minimum":-2,"maximum":2}}}`)

// liveState emits call.live_state every 20 s from the last 12 segments (P1).
func (h *Hero) liveState(ctx context.Context, callID string, snapshot func() []model.Segment) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		segs := snapshot()
		if len(segs) < 2 {
			continue
		}
		if len(segs) > 12 {
			segs = segs[len(segs)-12:]
		}
		resp, err := h.LLM.Chat(ctx, llm.Request{
			Messages: []llm.Message{
				{Role: "system", Content: "Z části přepisu hovoru urči téma (jedno z: " + strings.Join(h.Proc.TopicIDs, ", ") +
					"), krátký popis problému (nejvýš 12 slov, co zákazník hlásí, bez jmen) a náladu zákazníka. " +
					"Náladu posuď jen z replik zákazníka, zdvořilost operátora nepočítej: -2 rozzlobený (stěžuje si, zvyšuje hlas, vyhrožuje odchodem), " +
					"-1 podrážděný nebo netrpělivý, 0 neutrální, 1 spokojený (problém je vyřešen nebo děkuje), 2 nadšený. " +
					"Dokud problém není vyřešený, nálada je nejvýš 0. Vrať jen JSON."},
				{Role: "user", Content: pipeline.TranscriptText(segs, false)},
			},
			Temperature: 0, Seed: llm.Ptr(7), MaxTokens: 80, JSONSchema: liveStateSchema, SchemaName: "LiveState",
			Priority: llm.Interactive, Timeout: 10 * time.Second,
		})
		if err != nil {
			continue
		}
		var out struct {
			Topic          string `json:"topic"`
			IssueSignature string `json:"issue_signature"`
			Sentiment      int    `json:"sentiment"`
		}
		if json.Unmarshal([]byte(resp.Content), &out) == nil && ctx.Err() == nil {
			h.Bus.Publish("call.live_state", callID, events.M{"topic": out.Topic, "issue_signature": out.IssueSignature, "sentiment": out.Sentiment})
		}
	}
}
