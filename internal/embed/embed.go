// Package embed calls the OpenAI-compatible embeddings endpoint (Qwen3-Embedding).
// Documents go without prefix; queries get "Instruct: <task>\nQuery: <text>" (INVENTORY.md).
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL     string
	Model       string
	Instruction string
	Dim         int
	HTTP        *http.Client
	BatchSize   int
	// sem limits concurrent requests to the embed server.
	sem chan struct{}
}

func New(baseURL, model, instruction string, dim int) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), Model: model, Instruction: instruction, Dim: dim,
		HTTP: &http.Client{Timeout: 30 * time.Second}, BatchSize: 64, sem: make(chan struct{}, 8),
	}
}

// Query formats a retrieval query with the configured instruction.
func (c *Client) Query(text string) string {
	if c.Instruction == "" {
		return text
	}
	return "Instruct: " + c.Instruction + "\nQuery: " + text
}

// EmbedQuery embeds one query text (with instruction).
func (c *Client) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return c.EmbedQueryWith(ctx, c.Instruction, text)
}

// EmbedQueryWith embeds a query with a specific instruction.
func (c *Client) EmbedQueryWith(ctx context.Context, instruction, text string) ([]float32, error) {
	q := text
	if instruction != "" {
		q = "Instruct: " + instruction + "\nQuery: " + text
	}
	v, err := c.Embed(ctx, []string{q})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

// EmbedOne embeds a single document.
func (c *Client) EmbedOne(ctx context.Context, text string) ([]float32, error) {
	v, err := c.Embed(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

// Embed embeds documents in batches; vectors are L2-normalized.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	bs := c.BatchSize
	if bs <= 0 {
		bs = 64
	}
	for i := 0; i < len(texts); i += bs {
		j := min(i+bs, len(texts))
		var vs [][]float32
		var err error
		for attempt := 0; attempt < 2; attempt++ {
			vs, err = c.embedBatch(ctx, texts[i:j])
			if err == nil || ctx.Err() != nil {
				break
			}
			slog.Warn("embed failed", "attempt", attempt+1, "err", err)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, vs...)
	}
	return out, nil
}

func (c *Client) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	payload, _ := json.Marshal(map[string]any{"model": c.Model, "input": texts})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embed request: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		slog.Error("embed http error", "status", res.StatusCode, "body", string(body))
		return nil, fmt.Errorf("embed status %d: %.300s", res.StatusCode, body)
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("embed decode: %w", err)
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("embed: got %d vectors for %d inputs", len(out.Data), len(texts))
	}
	vs := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vs) {
			return nil, fmt.Errorf("embed: bad index %d", d.Index)
		}
		if c.Dim > 0 && len(d.Embedding) != c.Dim {
			return nil, fmt.Errorf("embed: dim %d, expected %d", len(d.Embedding), c.Dim)
		}
		vs[d.Index] = Normalize(d.Embedding)
	}
	return vs, nil
}

// Ping checks GET /models.
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}

// Normalize returns v scaled to unit length.
func Normalize(v []float32) []float32 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 {
		return v
	}
	n := float32(1 / math.Sqrt(s))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * n
	}
	return out
}

// Cosine of two normalized vectors.
func Cosine(a, b []float32) float64 {
	var s float64
	for i := range a {
		if i < len(b) {
			s += float64(a[i]) * float64(b[i])
		}
	}
	return s
}
