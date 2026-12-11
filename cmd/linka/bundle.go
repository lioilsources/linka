package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"linka/internal/api"
	"linka/internal/dataset"
	"linka/internal/webui"
)

// --- warm-qa ---

type qaEntry struct {
	Tokens    []qaToken       `json:"tokens"`
	Citations json.RawMessage `json:"citations"`
	Done      json.RawMessage `json:"done"`
}

type qaToken struct {
	TMS  int    `json:"t_ms"`
	Text string `json:"text"`
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, "; ") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// cmdWarmQA asks the prescribed questions against a running server and merges the answers
// with token timing into qa_cache.json (api.md). Run "before" ahead of H1, "after" after
// the runbook approval (and after H1 for the call questions).
func cmdWarmQA(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("warm-qa", flag.ExitOnError)
	cf := addCommon(fs)
	server := fs.String("server", "http://127.0.0.1:8700", "running linka serve")
	phase := fs.String("phase", "after", "before|after (bot keys)")
	out := fs.String("out", "qa_cache.json", "cache file to merge into")
	noCalls := fs.Bool("no-calls", false, "skip hero call questions")
	var botQ, allQ multiFlag
	fs.Var(&botQ, "bot-q", "bot question (repeatable; default: scenario B0 question)")
	fs.Var(&allQ, "all-q", "question over all calls (repeatable)")
	fs.Parse(args)
	if *phase != "before" && *phase != "after" {
		return errors.New("-phase must be before or after")
	}
	ds, err := dataset.Load(datasetDir(cf))
	if err != nil {
		return err
	}
	if len(botQ) == 0 {
		botQ = append(botQ, "Nejde mi internet, modem bliká oranžově.")
	}
	cache := map[string]qaEntry{}
	if b, err := os.ReadFile(*out); err == nil {
		if err := json.Unmarshal(b, &cache); err != nil {
			return fmt.Errorf("%s: %w", *out, err)
		}
	}
	key := os.Getenv("LINKA_DIRECTOR_KEY")
	ask := func(path string, body any) (qaEntry, error) { return sseAsk(ctx, *server+path, key, body) }
	n := 0
	if !*noCalls {
		for _, c := range ds.Day {
			if c.Hero == nil || len(c.Questions) == 0 {
				continue
			}
			for _, q := range c.Questions {
				e, err := ask("/api/calls/"+c.ID+"/ask", map[string]string{"question": q, "scope": "call"})
				if err != nil {
					slog.Warn("warm-qa call", "call", c.ID, "q", q, "err", err)
					continue
				}
				cache["call:"+c.ID+":"+q] = e
				n++
			}
		}
	}
	for _, q := range allQ {
		e, err := ask("/api/calls/c-00000/ask", map[string]string{"question": q, "scope": "all"})
		if err != nil {
			slog.Warn("warm-qa all", "q", q, "err", err)
			continue
		}
		cache["all:-:"+q] = e
		n++
	}
	for _, bot := range []string{"internal", "customer"} {
		for _, q := range botQ {
			e, err := ask("/api/chat", map[string]any{"bot": bot, "messages": []map[string]string{{"role": "user", "content": q}}})
			if err != nil {
				slog.Warn("warm-qa bot", "bot", bot, "err", err)
				continue
			}
			cache["bot:"+bot+":"+*phase+":"+q] = e
			n++
		}
	}
	b, _ := json.MarshalIndent(cache, "", " ")
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("warm-qa: %d answers (%s), %d entries in %s\n", n, *phase, len(cache), *out)
	return nil
}

func datasetDir(cf commonFlags) string {
	if *cf.dataset != "" {
		return *cf.dataset
	}
	if cfg, err := loadConfig(cf); err == nil {
		return cfg.Dataset
	}
	return "./dataset"
}

func sseAsk(ctx context.Context, u, key string, body any) (qaEntry, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return qaEntry{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-Director-Key", key)
	}
	start := time.Now()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return qaEntry{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		msg, _ := io.ReadAll(res.Body)
		return qaEntry{}, fmt.Errorf("status %d: %s", res.StatusCode, msg)
	}
	e := qaEntry{Tokens: []qaToken{}}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var event string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data := json.RawMessage(strings.TrimPrefix(line, "data: "))
			switch event {
			case "token":
				var t struct{ Text string }
				json.Unmarshal(data, &t)
				e.Tokens = append(e.Tokens, qaToken{TMS: int(time.Since(start).Milliseconds()), Text: t.Text})
			case "citations":
				e.Citations = data
			case "done":
				e.Done = data
			case "error":
				return qaEntry{}, fmt.Errorf("server: %s", data)
			}
		}
	}
	if e.Done == nil {
		return qaEntry{}, errors.New("no done event")
	}
	return e, sc.Err()
}

// --- bundle ---

var reCallRef = regexp.MustCompile(`"(?:call|source_call)":"([a-z]-\d{3,8})"|"(c-\d{3,8})"`)

// cmdBundle assembles the offline bundle: web build, cassette, state.json, calls/<id>.json,
// audio, qa_cache.json (plan §7.5).
func cmdBundle(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bundle", flag.ExitOnError)
	cf := addCommon(fs)
	rec := fs.String("recording", "", "cassette .jsonl (from serve -record)")
	out := fs.String("out", "bundle", "output directory")
	server := fs.String("server", "http://127.0.0.1:8700", "running linka serve (same run as the recording)")
	qa := fs.String("qa", "qa_cache.json", "qa cache from warm-qa")
	fs.Parse(args)
	if *rec == "" {
		return errors.New("-recording is required")
	}
	ds, err := dataset.Load(datasetDir(cf))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(*out, "calls"), 0o755); err != nil {
		return err
	}
	os.MkdirAll(filepath.Join(*out, "audio"), 0o755)
	// Web build.
	if webui.Present() {
		web := webui.FS()
		err := copyFS(web, *out)
		if err != nil {
			return err
		}
	} else {
		slog.Warn("no embedded web build; bundle will contain data only")
	}
	// Cassette.
	cas, err := os.ReadFile(*rec)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*out, "cassette.jsonl"), cas, 0o644); err != nil {
		return err
	}
	// State.
	state, err := httpGet(ctx, *server+"/api/state")
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	var sm map[string]any
	if json.Unmarshal(state, &sm) == nil {
		sm["mode"] = "replay"
		if cfgm, ok := sm["config"].(map[string]any); ok {
			cfgm["live_questions"] = false
			cfgm["join_url"] = nil
		}
		state, _ = json.MarshalIndent(sm, "", " ")
	}
	os.WriteFile(filepath.Join(*out, "state.json"), state, 0o644)
	// Calls: heroes, calls referenced by the cassette and the qa cache.
	ids := map[string]bool{}
	for _, c := range ds.Day {
		if c.Hero != nil || c.Audio != nil {
			ids[c.ID] = true
		}
	}
	qaRaw, _ := os.ReadFile(*qa)
	for _, src := range [][]byte{cas, qaRaw} {
		for _, m := range reCallRef.FindAllSubmatch(src, -1) {
			for _, g := range m[1:] {
				if len(g) > 0 {
					ids[string(g)] = true
				}
			}
		}
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	sort.Strings(list)
	nCalls, nAudio := 0, 0
	for _, id := range list {
		b, err := httpGet(ctx, *server+"/api/calls/"+id)
		if err != nil {
			continue
		}
		os.WriteFile(filepath.Join(*out, "calls", id+".json"), b, 0o644)
		nCalls++
		for _, ext := range []string{".mp3", ".peaks.json"} {
			if src, err := os.ReadFile(ds.AudioPath(id, ext)); err == nil {
				os.WriteFile(filepath.Join(*out, "audio", id+ext), src, 0o644)
				if ext == ".mp3" {
					nAudio++
				}
			}
		}
	}
	if qaRaw != nil {
		os.WriteFile(filepath.Join(*out, "qa_cache.json"), qaRaw, 0o644)
	} else {
		os.WriteFile(filepath.Join(*out, "qa_cache.json"), []byte("{}\n"), 0o644)
		slog.Warn("no qa cache; questions will be unavailable offline", "path", *qa)
	}
	fmt.Printf("bundle: %s (%d calls, %d audio, cassette %d KB)\n", *out, nCalls, nAudio, len(cas)/1024)
	return nil
}

func copyFS(src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		if d.Name() == ".keep" {
			return nil
		}
		target := filepath.Join(dst, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func httpGet(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GET %s: %d", u, res.StatusCode)
	}
	return b, err
}

// --- offline ---

// cmdOffline serves a bundle as static files (no GPU, no network). Range requests work
// for audio via http.FileServer.
func cmdOffline(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("offline", flag.ExitOnError)
	dir := fs.String("bundle", "./bundle", "bundle directory")
	listen := fs.String("listen", "127.0.0.1:8700", "listen address")
	fs.Parse(args)
	if _, err := os.Stat(filepath.Join(*dir, "cassette.jsonl")); err != nil {
		return fmt.Errorf("%s is not a bundle: %w", *dir, err)
	}
	h := api.StaticHandler(os.DirFS(*dir))
	mux := http.NewServeMux()
	// The live API is absent offline: answer 404 quickly so the web switches to the bundle.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.Handle("/", h)
	hs := &http.Server{Addr: *listen, Handler: mux, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { <-ctx.Done(); hs.Close() }()
	u := url.URL{Scheme: "http", Host: *listen, Path: "/"}
	fmt.Printf("linka offline: %s (bundle %s)\n", u.String(), *dir)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
