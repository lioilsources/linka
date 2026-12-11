package events

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fixedClock() func() time.Time {
	t := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	return func() time.Time { t = t.Add(100 * time.Millisecond); return t }
}

func TestSamplesValidEnvelopes(t *testing.T) {
	f, err := os.Open("../../contracts/samples.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var last int64
	for sc.Scan() {
		var ev Event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.ID <= last || ev.Run == 0 || ev.Type == "" || ev.Beat == "" || len(ev.Data) == 0 {
			t.Fatalf("bad envelope: %s", sc.Text())
		}
		if _, err := time.Parse("2006-01-02T15:04:05.000Z", ev.TS); err != nil {
			t.Fatalf("ts: %v", err)
		}
		last = ev.ID
	}
}

func TestBusEnvelopeAndBacklog(t *testing.T) {
	b := NewBus("t", 41, nil, fixedClock())
	defer b.Close()
	b.NewRun(3, nil)
	b.SetScene(50712.44, "B1")
	ev := b.Publish("transcript.segment", "c-1", M{"seq": 1})
	if ev.ID != 42 || ev.Run != 3 || ev.ST != 50712.4 || ev.Beat != "B1" || ev.Call != "c-1" {
		t.Fatalf("%+v", ev)
	}
	raw, _ := json.Marshal(ev)
	for _, k := range []string{`"id":42`, `"run":3`, `"ts":"2026-12-15T12:00:00.100Z"`, `"type":"transcript.segment"`, `"call":"c-1"`, `"data":{"seq":1}`} {
		if !strings.Contains(string(raw), k) {
			t.Fatalf("missing %s in %s", k, raw)
		}
	}
	noCall := b.Publish("clock.tick", "", nil)
	raw, _ = json.Marshal(noCall)
	if strings.Contains(string(raw), `"call"`) || !strings.Contains(string(raw), `"data":{}`) {
		t.Fatalf("%s", raw)
	}
	backlog, _, cancel := b.Subscribe(42)
	defer cancel()
	if len(backlog) != 1 || backlog[0].ID != 43 {
		t.Fatalf("backlog %+v", backlog)
	}
	b.NewRun(4, nil)
	backlog, _, cancel2 := b.Subscribe(0)
	defer cancel2()
	if len(backlog) != 0 {
		t.Fatal("new run must start with empty log")
	}
}

func TestSSEStream(t *testing.T) {
	b := NewBus("t", 0, nil, fixedClock())
	defer b.Close()
	b.NewRun(1, nil)
	b.Publish("story.beat", "", M{"id": "B0"})
	b.Publish("clock.tick", "", M{"st": 1})
	srv := httptest.NewServer(http.HandlerFunc(b.ServeSSE))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"?since=0", nil)
	req.Header.Set("Last-Event-ID", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatal(ct)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		b.Publish("gpu.sample", "", M{"util": 1})
	}()
	sc := bufio.NewScanner(res.Body)
	var got []string
	for sc.Scan() && len(got) < 2 {
		if l := sc.Text(); strings.HasPrefix(l, "event: ") {
			got = append(got, strings.TrimPrefix(l, "event: "))
		}
	}
	if strings.Join(got, ",") != "clock.tick,gpu.sample" {
		t.Fatalf("got %v (Last-Event-ID must win over since)", got)
	}
}

func TestRecorderCassette(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/x.jsonl"
	clock := fixedClock()
	b := NewBus("t", 0, nil, clock)
	defer b.Close()
	rec := NewRecorder(path, clock)
	b.NewRun(7, nil)
	b.AddSink(rec)
	b.Publish("story.beat", "", M{"id": "B0"})
	rec.Close()
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"kind":"cassette"`) || !strings.Contains(lines[0], `"run":7`) ||
		!strings.Contains(lines[1], `"wall_ms":`) {
		t.Fatalf("%s", data)
	}
}
