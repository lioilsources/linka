// Package events is the event bus (contracts/events.md): monotonic ids, in-memory log of the
// current run for SSE replay, async persistence to the events table and optional cassette recording.
package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// M is a shorthand for event payloads.
type M = map[string]any

// Event is the envelope from contracts/events.md.
type Event struct {
	ID   int64           `json:"id"`
	Run  int64           `json:"run"`
	TS   string          `json:"ts"`
	ST   float64         `json:"st"`
	Beat string          `json:"beat"`
	Type string          `json:"type"`
	Call string          `json:"call,omitempty"`
	Data json.RawMessage `json:"data"`

	// At is the wall time of publication (not serialized; used by the recorder).
	At time.Time `json:"-"`
}

// Store persists events (implemented by the store package; nil = memory only).
type Store interface {
	InsertEvents(ctx context.Context, tenant string, evs []Event) error
}

// Sink receives every published event synchronously (cassette recorder, tests).
type Sink interface {
	Write(ev Event)
	NewRun(run int64)
}

type subscriber struct {
	ch chan Event
}

// Bus fans events out to SSE subscribers.
type Bus struct {
	tenant string
	now    func() time.Time
	store  Store

	mu     sync.Mutex
	nextID int64
	run    int64
	st     float64
	beat   string
	log    []Event
	subs   map[*subscriber]struct{}
	sinks  []Sink

	persist chan Event
	done    chan struct{}
}

// NewBus creates a bus. lastID is the highest id already stored (ids stay monotonic across restarts).
func NewBus(tenant string, lastID int64, store Store, now func() time.Time) *Bus {
	if now == nil {
		now = time.Now
	}
	b := &Bus{
		tenant: tenant, now: now, store: store, nextID: lastID + 1,
		subs: map[*subscriber]struct{}{}, beat: "B0",
		persist: make(chan Event, 8192), done: make(chan struct{}),
	}
	go b.persistLoop()
	return b
}

// AddSink registers a synchronous observer.
func (b *Bus) AddSink(s Sink) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sinks = append(b.sinks, s)
	s.NewRun(b.run)
}

// SetScene updates the scenario time and beat stamped on following events.
func (b *Bus) SetScene(st float64, beat string) {
	b.mu.Lock()
	b.st, b.beat = st, beat
	b.mu.Unlock()
}

// Scene returns the current scenario time and beat.
func (b *Bus) Scene() (float64, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st, b.beat
}

// Run returns the current run number.
func (b *Bus) Run() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.run
}

// NewRun switches to run and drops the in-memory log. Subscribers stay connected and
// receive the new run's events (the run field tells clients to reset).
func (b *Bus) NewRun(run int64, restored []Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.run = run
	b.log = append([]Event(nil), restored...)
	for _, ev := range restored {
		if ev.ID >= b.nextID {
			b.nextID = ev.ID + 1
		}
	}
	for _, s := range b.sinks {
		s.NewRun(run)
	}
}

// Publish stamps and distributes an event. data is marshalled to JSON.
func (b *Bus) Publish(typ, call string, data any) Event {
	raw, err := json.Marshal(data)
	if err != nil {
		slog.Error("event marshal", "type", typ, "err", err)
		raw = []byte("{}")
	}
	if string(raw) == "null" {
		raw = []byte("{}")
	}
	b.mu.Lock()
	now := b.now()
	ev := Event{
		ID: b.nextID, Run: b.run, TS: now.UTC().Format("2006-01-02T15:04:05.000Z"),
		ST: round1(b.st), Beat: b.beat, Type: typ, Call: call, Data: raw, At: now,
	}
	b.nextID++
	b.log = append(b.log, ev)
	for s := range b.subs {
		select {
		case s.ch <- ev:
		default:
			// Slow client: drop it; it reconnects with Last-Event-ID.
			close(s.ch)
			delete(b.subs, s)
		}
	}
	for _, s := range b.sinks {
		s.Write(ev)
	}
	b.mu.Unlock()
	if b.store != nil {
		select {
		case b.persist <- ev:
		default:
			slog.Warn("event persist queue full, dropping", "id", ev.ID)
		}
	}
	return ev
}

// Subscribe returns the backlog of the current run after since and a live channel.
func (b *Bus) Subscribe(since int64) ([]Event, <-chan Event, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var backlog []Event
	for _, ev := range b.log {
		if ev.ID > since {
			backlog = append(backlog, ev)
		}
	}
	s := &subscriber{ch: make(chan Event, 1024)}
	b.subs[s] = struct{}{}
	cancel := func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, ok := b.subs[s]; ok {
			delete(b.subs, s)
			close(s.ch)
		}
	}
	return backlog, s.ch, cancel
}

// Log returns a copy of the current run's events.
func (b *Bus) Log() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Event(nil), b.log...)
}

// Close flushes persistence.
func (b *Bus) Close() {
	close(b.persist)
	<-b.done
}

func (b *Bus) persistLoop() {
	defer close(b.done)
	if b.store == nil {
		for range b.persist {
		}
		return
	}
	batch := make([]Event, 0, 256)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := b.store.InsertEvents(ctx, b.tenant, batch); err != nil {
			slog.Error("persist events", "n", len(batch), "err", err)
		}
		cancel()
		batch = batch[:0]
	}
	for ev := range b.persist {
		batch = append(batch, ev)
	drain:
		for len(batch) < 256 {
			select {
			case e, ok := <-b.persist:
				if !ok {
					break drain
				}
				batch = append(batch, e)
			default:
				break drain
			}
		}
		flush()
	}
	flush()
}

func round1(f float64) float64 {
	return float64(int64(f*10+0.5)) / 10
}
