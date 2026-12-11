package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSemaphorePriority(t *testing.T) {
	s := NewSemaphore(1)
	ctx := context.Background()
	if err := s.Acquire(ctx, Batch); err != nil {
		t.Fatal(err)
	}
	order := make(chan Priority, 3)
	for _, p := range []Priority{Batch, PostCall, Interactive} {
		go func(p Priority) {
			s.Acquire(ctx, p)
			order <- p
			s.Release()
		}(p)
		time.Sleep(20 * time.Millisecond) // enqueue in this order
	}
	s.Release()
	got := []Priority{<-order, <-order, <-order}
	if got[0] != Interactive || got[1] != PostCall || got[2] != Batch {
		t.Fatalf("order %v", got)
	}
	cctx, cancel := context.WithCancel(ctx)
	s.Acquire(ctx, Batch)
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if err := s.Acquire(cctx, Interactive); err == nil {
		t.Fatal("expected ctx error")
	}
	s.Release()
	if s.InUse() != 0 {
		t.Fatalf("in use %d", s.InUse())
	}
}

func TestChatRetryAndSchema(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if calls.Add(1) == 1 {
			w.WriteHeader(500)
			w.Write([]byte(`{"error":"boom"}`))
			return
		}
		rf := body["response_format"].(map[string]any)
		if rf["type"] != "json_schema" || body["seed"].(float64) != 7 || body["max_tokens"].(float64) != 900 {
			t.Errorf("body %v", body)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"a\":1}"}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`)
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "m", 2, time.Second)
	resp, err := c.Chat(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}},
		Seed: Ptr(7), MaxTokens: 900, JSONSchema: json.RawMessage(`{"type":"object"}`)})
	if err != nil || resp.Content != `{"a":1}` || resp.Usage.CompletionTokens != 3 || calls.Load() != 2 {
		t.Fatalf("%v %+v %d", err, resp, calls.Load())
	}
}

func TestStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, tok := range []string{"Ahoj", " světe"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", tok)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL, "m", 1, time.Second)
	var sb strings.Builder
	resp, err := c.Stream(context.Background(), Request{}, func(s string) { sb.WriteString(s) })
	if err != nil || sb.String() != "Ahoj světe" || resp.Content != "Ahoj světe" || resp.Usage.CompletionTokens != 2 {
		t.Fatalf("%v %q %+v", err, sb.String(), resp)
	}
}
