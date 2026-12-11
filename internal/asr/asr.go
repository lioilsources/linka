// Package asr calls the Whisper (speaches) transcription endpoint and filters hallucinations.
package asr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type Client struct {
	BaseURL  string
	Model    string
	Language string
	Prompt   string
	HTTP     *http.Client
	sem      chan struct{}
}

func New(baseURL, model, language, prompt string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), Model: model, Language: language, Prompt: prompt,
		HTTP: &http.Client{Timeout: 30 * time.Second}, sem: make(chan struct{}, 8),
	}
}

// Transcribe sends a WAV and returns the filtered text ("" when dropped as hallucination).
func (c *Client) Transcribe(ctx context.Context, wav []byte) (string, error) {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		text, err := c.once(ctx, wav)
		if err == nil {
			return Clean(text), nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		slog.Warn("asr failed", "attempt", attempt+1, "err", err)
	}
	return "", lastErr
}

func (c *Client) once(ctx context.Context, wav []byte) (string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "segment.wav")
	fw.Write(wav)
	fields := map[string]string{
		"model": c.Model, "language": c.Language, "temperature": "0",
		"response_format": "json", "vad_filter": "true",
	}
	// The prompt is mandatory: without it short Czech segments loop (INVENTORY.md).
	fields["prompt"] = c.Prompt
	if fields["prompt"] == "" {
		fields["prompt"] = "Jiskra Mobil"
	}
	for k, v := range fields {
		if v != "" {
			mw.WriteField(k, v)
		}
	}
	mw.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/audio/transcriptions", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("asr request: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		slog.Error("asr http error", "status", res.StatusCode, "body", string(body))
		return "", fmt.Errorf("asr status %d: %.300s", res.StatusCode, body)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("asr decode: %w", err)
	}
	return out.Text, nil
}

// Ping checks the server is reachable (speaches returns 500 on /models, so /health is used).
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	base := strings.TrimSuffix(c.BaseURL, "/v1")
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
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

var hallucinationMarkers = []string{
	"titulky vytvořil", "titulky:", "amara.org", "www.", "http", "děkuji za pozornost",
	"subtitles",
}

// Clean drops known hallucinations and repetition loops; returns trimmed text or "".
func Clean(text string) string {
	t := strings.TrimSpace(text)
	if t == "" {
		return ""
	}
	low := strings.ToLower(t)
	for _, m := range hallucinationMarkers {
		if strings.Contains(low, m) {
			return ""
		}
	}
	if Repetitive(t) {
		return ""
	}
	return t
}

// Repetitive reports the same word 4+ times in a row (Whisper loop without prompt).
func Repetitive(text string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	run := 1
	for i := 1; i < len(words); i++ {
		if words[i] == words[i-1] {
			run++
			if run >= 4 {
				return true
			}
		} else {
			run = 1
		}
	}
	return false
}
