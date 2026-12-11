package events

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// KeepAlive is the SSE comment interval (events.md: 15 s).
var KeepAlive = 15 * time.Second

// ServeSSE implements GET /api/events?since=<id> (Last-Event-ID header wins).
func (b *Bus) ServeSSE(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, `{"error":"streaming unsupported"}`, http.StatusInternalServerError)
		return
	}
	var since int64
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		since, _ = strconv.ParseInt(v, 10, 64)
	} else if v := r.URL.Query().Get("since"); v != "" {
		since, _ = strconv.ParseInt(v, 10, 64)
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	backlog, ch, cancel := b.Subscribe(since)
	defer cancel()
	fmt.Fprint(w, "retry: 1000\n\n")
	for _, ev := range backlog {
		writeSSE(w, ev)
	}
	fl.Flush()

	tick := time.NewTicker(KeepAlive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			writeSSE(w, ev)
			// Drain whatever is queued before flushing.
			for n := 0; n < 256; n++ {
				select {
				case ev2, ok2 := <-ch:
					if !ok2 {
						fl.Flush()
						return
					}
					writeSSE(w, ev2)
					continue
				default:
				}
				break
			}
			fl.Flush()
		case <-tick.C:
			fmt.Fprint(w, ": keepalive\n\n")
			fl.Flush()
		}
	}
}

func writeSSE(w http.ResponseWriter, ev Event) {
	b, _ := json.Marshal(ev)
	fmt.Fprintf(w, "event: %s\nid: %d\ndata: %s\n\n", ev.Type, ev.ID, b)
}

// Recorder writes a cassette (events.md §Kazeta). On a new run it rotates the file:
// the previous run is kept as <path>.run<N>.jsonl.
type Recorder struct {
	mu    sync.Mutex
	path  string
	f     *os.File
	w     *bufio.Writer
	start time.Time
	run   int64
	now   func() time.Time
}

// NewRecorder opens path for writing.
func NewRecorder(path string, now func() time.Time) *Recorder {
	if now == nil {
		now = time.Now
	}
	return &Recorder{path: path, now: now}
}

func (r *Recorder) NewRun(run int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f != nil {
		r.w.Flush()
		r.f.Close()
		if r.run != run {
			_ = os.Rename(r.path, fmt.Sprintf("%s.run%d.jsonl", trimExt(r.path), r.run))
		}
	}
	f, err := os.Create(r.path)
	if err != nil {
		r.f = nil
		return
	}
	r.f, r.w, r.run, r.start = f, bufio.NewWriter(f), run, r.now()
	hdr, _ := json.Marshal(M{"kind": "cassette", "version": 1, "run": run, "created": r.start.UTC().Format(time.RFC3339)})
	r.w.Write(hdr)
	r.w.WriteByte('\n')
	r.w.Flush()
}

type recorded struct {
	Event
	WallMS int64 `json:"wall_ms"`
}

func (r *Recorder) Write(ev Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.w == nil {
		return
	}
	b, _ := json.Marshal(recorded{Event: ev, WallMS: ev.At.Sub(r.start).Milliseconds()})
	r.w.Write(b)
	r.w.WriteByte('\n')
	// Flush on every story beat and periodically so a crash keeps most of the tape.
	if ev.Type != "clock.tick" && ev.Type != "gpu.sample" || r.w.Buffered() > 32<<10 {
		r.w.Flush()
	}
}

// Close flushes the cassette.
func (r *Recorder) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f != nil {
		r.w.Flush()
		r.f.Close()
		r.f, r.w = nil, nil
	}
}

func trimExt(p string) string {
	if len(p) > 6 && p[len(p)-6:] == ".jsonl" {
		return p[:len(p)-6]
	}
	return p
}
