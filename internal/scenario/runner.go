// Package scenario drives the demo story (plan §10): beats, scenario clock, background
// call completions from the day template and live hero calls.
package scenario

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"linka/internal/dataset"
	"linka/internal/events"
	"linka/internal/pipeline"
	"linka/internal/store"
)

// HeroPlayer plays a realtime call (implemented by Hero).
type HeroPlayer interface {
	Play(ctx context.Context, call *dataset.Call) error
}

// Runner is the director's state machine.
type Runner struct {
	DS        *dataset.Dataset
	Bus       *events.Bus
	Proc      *pipeline.Processor
	Store     *store.Store
	Hero      HeroPlayer
	Templates []*store.TemplateCall
	Now       func() time.Time
	Tick      time.Duration // 1 s

	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	beat     int
	st       float64
	speed    float64
	mode     string
	nextTpl  int // index into Templates of the next call to complete
	played   map[string]bool
	heroLive string // call id being played
	queue    chan *store.TemplateCall
	callByID map[string]*dataset.Call
}

func (r *Runner) beats() []dataset.Beat { return r.DS.Scenario.Beats }

// Reset starts a new run: new DB run, fresh pipeline state, beat B0. Idempotent; returns the run id.
func (r *Runner) Reset(ctx context.Context) (int64, error) {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	old := r.Bus.Run()
	run, err := r.Store.NewRun(ctx)
	if err != nil {
		return 0, err
	}
	if err := r.Proc.SetRun(ctx, run); err != nil {
		return 0, err
	}
	r.Bus.NewRun(run, nil)

	rctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.ctx, r.cancel = rctx, cancel
	r.beat, r.speed, r.mode, r.nextTpl = 0, 0, "live", 0
	r.played = map[string]bool{}
	r.heroLive = ""
	r.queue = make(chan *store.TemplateCall, 4096)
	if r.callByID == nil {
		r.callByID = map[string]*dataset.Call{}
		for i := range r.DS.Day {
			r.callByID[r.DS.Day[i].ID] = &r.DS.Day[i]
		}
	}
	if b := r.beats(); len(b) > 0 {
		r.st = b[0].StFrom
	}
	r.mu.Unlock()

	go r.worker(rctx, r.queue)
	go r.loop(rctx)
	r.enterBeat(0)
	if old > 0 && old != run {
		go func() {
			if err := r.Store.DeleteRun(context.Background(), old); err != nil {
				slog.Error("delete old run", "run", old, "err", err)
			}
		}()
	}
	slog.Info("new run", "run", run)
	return run, nil
}

// Status returns the director view of the state.
func (r *Runner) Status() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := ""
	if b := r.beats(); r.beat < len(b) {
		id = b[r.beat].ID
	}
	return map[string]any{"run": r.Bus.Run(), "beat_index": r.beat, "beat": id, "st": r.st, "speed": r.speed, "mode": r.mode, "hero_live": r.heroLive}
}

// Beat moves to an absolute index or by delta.
func (r *Runner) Beat(index *int, delta int) error {
	r.mu.Lock()
	target := r.beat + delta
	if index != nil {
		target = *index
	}
	n := len(r.beats())
	r.mu.Unlock()
	if target < 0 || target >= n {
		return fmt.Errorf("beat %d out of range 0..%d", target, n-1)
	}
	r.enterBeat(target)
	return nil
}

// Replay broadcasts "switch to recording" (story.beat with mode replay).
func (r *Runner) Replay() {
	r.mu.Lock()
	r.mode = "replay"
	idx := r.beat
	r.mu.Unlock()
	r.publishBeat(idx)
}

func (r *Runner) publishBeat(idx int) {
	b := r.beats()[idx]
	r.mu.Lock()
	mode := r.mode
	st := r.st
	r.mu.Unlock()
	r.Bus.SetScene(st, b.ID)
	data := events.M{"index": idx, "id": b.ID, "title": b.Title, "kind": b.Kind, "mode": mode}
	if b.Call != "" {
		data["call"] = b.Call
	}
	r.Bus.Publish("story.beat", "", data)
}

func (r *Runner) enterBeat(idx int) {
	b := r.beats()[idx]
	r.mu.Lock()
	forward := idx >= r.beat
	r.beat = idx
	ctx := r.ctx
	// Jumping forward in scenario time completes the skipped background calls first.
	var gapTo float64
	if forward && (b.Kind == "fast" || b.Kind == "realtime") && b.StFrom > r.st {
		gapTo = b.StFrom
	}
	switch b.Kind {
	case "fast":
		if b.WallS > 0 && b.StTo > b.StFrom {
			r.speed = (b.StTo - b.StFrom) / b.WallS
		} else {
			r.speed = 60
		}
	case "realtime":
		r.speed = 1
	default:
		r.speed = 0
	}
	r.mu.Unlock()
	if gapTo > 0 {
		r.advanceTo(gapTo)
	}
	r.publishBeat(idx)
	if b.Kind == "realtime" && b.Call != "" {
		r.mu.Lock()
		already := r.played[b.Call]
		r.played[b.Call] = true
		call := r.callByID[b.Call]
		r.mu.Unlock()
		if call == nil {
			slog.Error("realtime beat call not in day dataset", "call", b.Call)
			return
		}
		if !already {
			r.mu.Lock()
			r.heroLive = call.ID
			r.mu.Unlock()
			go func() {
				if err := r.Hero.Play(ctx, call); err != nil && ctx.Err() == nil {
					slog.Error("hero call", "call", call.ID, "err", err)
				}
				r.mu.Lock()
				if r.heroLive == call.ID {
					r.heroLive = ""
					// The clock runs 1x only until the end of the call.
					if r.beats()[r.beat].Call == call.ID {
						r.speed = 0
					}
				}
				r.mu.Unlock()
			}()
		}
	}
}

// advanceTo moves scenario time and queues template calls that ended meanwhile.
func (r *Runner) advanceTo(st float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st < r.st {
		return
	}
	r.st = st
	for r.nextTpl < len(r.Templates) && r.Templates[r.nextTpl].StEnd <= st {
		t := r.Templates[r.nextTpl]
		r.nextTpl++
		select {
		case r.queue <- t:
		default:
			slog.Warn("template queue full", "call", t.CallID)
		}
	}
	_, beat := r.Bus.Scene()
	r.Bus.SetScene(st, beat)
}

func (r *Runner) loop(ctx context.Context) {
	tick := r.Tick
	if tick <= 0 {
		tick = time.Second
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.mu.Lock()
			speed := r.speed
			st := r.st
			b := r.beats()[r.beat]
			r.mu.Unlock()
			if speed > 0 {
				next := st + speed*tick.Seconds()
				if b.Kind == "fast" && b.StTo > 0 && next >= b.StTo {
					next = b.StTo
					r.mu.Lock()
					r.speed = 0
					r.mu.Unlock()
				}
				r.advanceTo(next)
				st = next
			}
			r.Bus.Publish("clock.tick", "", events.M{"st": round1(st), "speed": speed})
		}
	}
}

func (r *Runner) worker(ctx context.Context, q chan *store.TemplateCall) {
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-q:
			call := r.callByID[t.CallID]
			if call == nil {
				continue
			}
			if err := r.Proc.CompleteTemplate(ctx, t, call); err != nil && ctx.Err() == nil {
				slog.Error("complete template", "call", t.CallID, "err", err)
			}
		}
	}
}

// SceneST returns current scenario time.
func (r *Runner) SceneST() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }
