// Package llm is an OpenAI-compatible chat client (vLLM) with a 3-priority semaphore,
// timeouts, one retry and error-body logging (MODEL_NOTES general rules).
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Priority orders waiters on the semaphore (plan §7.1).
type Priority int

const (
	Interactive Priority = iota // questions, chat, hints
	PostCall                    // analysis after a live call
	Batch                       // seed, day template, bench
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request is a chat completion request; zero values are omitted.
type Request struct {
	Messages    []Message
	Temperature float64
	Seed        *int
	MaxTokens   int
	// JSONSchema, when set, enables structured output (response_format json_schema).
	JSONSchema json.RawMessage
	SchemaName string
	// JSONObject requests response_format json_object (cheaper in batch).
	JSONObject bool
	Priority   Priority
	Timeout    time.Duration
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type Response struct {
	Content string
	Usage   Usage
	Latency time.Duration
	TTFT    time.Duration
	// FinishReason is set for non-streamed calls; "length" means the output was cut.
	FinishReason string
}

type Client struct {
	BaseURL string
	Model   string
	HTTP    *http.Client
	Sem     *Semaphore
	Timeout time.Duration
}

func New(baseURL, model string, concurrency int, timeout time.Duration) *Client {
	if concurrency <= 0 {
		concurrency = 16
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), Model: model,
		HTTP: &http.Client{}, Sem: NewSemaphore(concurrency), Timeout: timeout,
	}
}

func (c *Client) body(req Request, stream bool) map[string]any {
	b := map[string]any{
		"model":       c.Model,
		"messages":    req.Messages,
		"temperature": req.Temperature,
	}
	if req.Seed != nil {
		b["seed"] = *req.Seed
	}
	if req.MaxTokens > 0 {
		b["max_tokens"] = req.MaxTokens
	}
	if len(req.JSONSchema) > 0 {
		name := req.SchemaName
		if name == "" {
			name = "output"
		}
		b["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": name, "schema": req.JSONSchema, "strict": true},
		}
	} else if req.JSONObject {
		b["response_format"] = map[string]any{"type": "json_object"}
	}
	if stream {
		b["stream"] = true
		b["stream_options"] = map[string]any{"include_usage": true}
	}
	return b
}

// Chat runs a non-streaming completion with one retry.
func (c *Client) Chat(ctx context.Context, req Request) (*Response, error) {
	if err := c.Sem.Acquire(ctx, req.Priority); err != nil {
		return nil, err
	}
	defer c.Sem.Release()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := c.chatOnce(ctx, req)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		slog.Warn("llm chat failed", "attempt", attempt+1, "err", err)
	}
	return nil, lastErr
}

func (c *Client) timeout(req Request) time.Duration {
	if req.Timeout > 0 {
		return req.Timeout
	}
	return c.Timeout
}

func (c *Client) chatOnce(ctx context.Context, req Request) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout(req))
	defer cancel()
	payload, _ := json.Marshal(c.body(req, false))
	start := time.Now()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("llm request: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("llm read: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		slog.Error("llm http error", "status", res.StatusCode, "body", truncate(string(body), 2000))
		return nil, fmt.Errorf("llm status %d: %s", res.StatusCode, truncate(string(body), 300))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("llm decode: %w", err)
	}
	if len(out.Choices) == 0 {
		return nil, errors.New("llm: no choices")
	}
	lat := time.Since(start)
	return &Response{Content: out.Choices[0].Message.Content, Usage: out.Usage, Latency: lat, TTFT: lat,
		FinishReason: out.Choices[0].FinishReason}, nil
}

// Stream runs a streaming completion, calling onToken for each content delta.
// It retries once only if nothing has been streamed yet.
func (c *Client) Stream(ctx context.Context, req Request, onToken func(string)) (*Response, error) {
	if err := c.Sem.Acquire(ctx, req.Priority); err != nil {
		return nil, err
	}
	defer c.Sem.Release()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		streamed := false
		resp, err := c.streamOnce(ctx, req, func(s string) { streamed = true; onToken(s) })
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if streamed || ctx.Err() != nil {
			break
		}
		slog.Warn("llm stream failed", "attempt", attempt+1, "err", err)
	}
	return nil, lastErr
}

func (c *Client) streamOnce(ctx context.Context, req Request, onToken func(string)) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout(req))
	defer cancel()
	payload, _ := json.Marshal(c.body(req, true))
	start := time.Now()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("llm request: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		slog.Error("llm http error", "status", res.StatusCode, "body", truncate(string(body), 2000))
		return nil, fmt.Errorf("llm status %d: %s", res.StatusCode, truncate(string(body), 300))
	}
	out := &Response{}
	var sb strings.Builder
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *Usage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			out.Usage = *chunk.Usage
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content == "" {
				continue
			}
			if out.TTFT == 0 {
				out.TTFT = time.Since(start)
			}
			sb.WriteString(ch.Delta.Content)
			onToken(ch.Delta.Content)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("llm stream: %w", err)
	}
	out.Content = sb.String()
	out.Latency = time.Since(start)
	return out, nil
}

// Ping checks GET /models.
func (c *Client) Ping(ctx context.Context) error {
	return ping(ctx, c.HTTP, c.BaseURL+"/models")
}

func ping(ctx context.Context, hc *http.Client, url string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Ptr is a helper for optional ints.
func Ptr(i int) *int { return &i }
