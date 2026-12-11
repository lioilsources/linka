// Package api is the HTTP surface (contracts/api.md).
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"linka/internal/asr"
	"linka/internal/config"
	"linka/internal/dataset"
	"linka/internal/embed"
	"linka/internal/events"
	"linka/internal/llm"
	"linka/internal/model"
	"linka/internal/pipeline"
	"linka/internal/rag"
	"linka/internal/scenario"
	"linka/internal/store"
)

// Server wires handlers.
type Server struct {
	Cfg    *config.Config
	DS     *dataset.Dataset
	Bus    *events.Bus
	Store  *store.Store
	Proc   *pipeline.Processor
	Runner *scenario.Runner
	RAG    *rag.Service
	LLM    *llm.Client
	Emb    *embed.Client
	ASR    *asr.Client
	Web    fs.FS
	GPU    *GPUSampler

	baselineOnce sync.Once
	baseline     *store.Baseline

	audMu      sync.Mutex
	audEnabled bool
	audSeq     int
	audLast    map[string]time.Time
	audCount   map[string]int
	audAsk     chan struct{} // max 8 concurrent audience answers
}

// Handler returns the router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/events", s.Bus.ServeSSE)
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/calls", s.listCalls)
	mux.HandleFunc("GET /api/calls/{id}", s.getCall)
	mux.HandleFunc("POST /api/calls/{id}/ask", s.ask)
	mux.HandleFunc("POST /api/chat", s.chat)
	mux.HandleFunc("GET /api/runbooks/{id}", s.getRunbook)
	mux.HandleFunc("POST /api/runbooks/{id}/approve", s.approveRunbook)
	mux.HandleFunc("POST /api/director/beat", s.director(s.beat))
	mux.HandleFunc("POST /api/director/reset", s.director(s.reset))
	mux.HandleFunc("POST /api/director/replay", s.director(s.replay))
	mux.HandleFunc("POST /api/director/audience", s.director(s.audience))
	mux.HandleFunc("GET /api/director/status", s.director(s.status))
	mux.HandleFunc("POST /api/join/ask", s.joinAsk)
	mux.HandleFunc("GET /audio/{file}", s.audio)
	mux.Handle("GET /replay/", http.StripPrefix("/replay/", s.replayBundle()))
	mux.Handle("/", s.static())
	return logRequests(mux)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
	return json.NewDecoder(r.Body).Decode(v)
}

// --- health ---

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	type res struct {
		name string
		err  error
	}
	checks := map[string]func(context.Context) error{
		"llm":   s.LLM.Ping,
		"embed": s.Emb.Ping,
		"asr":   s.ASR.Ping,
		"db":    func(ctx context.Context) error { return s.Store.DB.Ping(ctx) },
		"gpu": func(ctx context.Context) error {
			if s.GPU == nil {
				return errors.New("no sampler")
			}
			_, err := s.GPU.Sample(ctx)
			return err
		},
	}
	ch := make(chan res, len(checks))
	for name, fn := range checks {
		go func() {
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			ch <- res{name, fn(c)}
		}()
	}
	out := map[string]any{}
	detail := map[string]any{}
	for range checks {
		x := <-ch
		if x.err != nil {
			out[x.name] = "down"
			detail[x.name] = x.err.Error()
		} else {
			out[x.name] = "ok"
		}
	}
	detail["run"] = s.Bus.Run()
	detail["llm_in_use"] = s.LLM.Sem.InUse()
	detail["web"] = s.Web != nil
	out["detail"] = detail
	writeJSON(w, http.StatusOK, out)
}

// --- state ---

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	s.baselineOnce.Do(func() {
		b, err := s.Store.ComputeBaseline(r.Context(), s.day(), 300)
		if err != nil {
			slog.Error("baseline", "err", err)
			b = &store.Baseline{BucketS: 300, TopicShare: map[string]float64{}, AHTS: map[string]float64{}}
		}
		s.baseline = b
	})
	beats := make([]map[string]any, len(s.DS.Scenario.Beats))
	for i, b := range s.DS.Scenario.Beats {
		var call any
		if b.Call != "" {
			call = b.Call
		}
		beats[i] = map[string]any{"index": i, "id": b.ID, "title": b.Title, "kind": b.Kind, "st_from": b.StFrom,
			"st_to": b.StTo, "wall_s": b.WallS, "call": call, "note": b.Note}
	}
	agents := make([]map[string]any, len(s.DS.Agents))
	for i, a := range s.DS.Agents {
		agents[i] = map[string]any{"id": a.ID, "name": a.Name, "short": a.Short, "team": a.Team}
	}
	baseline := map[string]any{
		"bucket_s": s.baseline.BucketS, "buckets": s.baseline.Buckets, "topic_share": s.baseline.TopicShare,
		"aht_s": s.baseline.AHTS, "incident_aht_model_s": s.incidentAHT(),
	}
	if baseline["buckets"] == nil {
		baseline["buckets"] = []any{}
	}
	var joinURL any
	if s.Cfg.JoinURL != "" {
		joinURL = s.Cfg.JoinURL
	}
	st := s.Runner.Status()
	attribution := s.DS.Manifest.Attribution
	if attribution == nil {
		attribution = []string{}
	}
	brand := s.DS.Manifest.Brand
	if brand == "" {
		brand = "Jiskra Mobil"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tenant": s.Cfg.Tenant, "run": s.Bus.Run(), "mode": st["mode"], "brand": brand, "day": s.day(),
		"beats": beats, "beat_index": st["beat_index"], "st": st["st"],
		"taxonomy": json.RawMessage(s.DS.Taxonomy.Raw), "agents": agents, "baseline": baseline,
		"measured": map[string]any{"bench": s.report("bench.json"), "hints_eval": s.report("hints_eval.json"), "seed_eval": s.report("seed_eval.json")},
		"config": map[string]any{"gpu_price_czk_per_hour": s.Cfg.GPU.PriceCZKPerHour, "tau_show": s.Cfg.Assist.TauShow,
			"join_url": joinURL, "live_questions": true},
		"attribution": attribution,
	})
}

func (s *Server) day() string {
	if s.DS.Scenario.Day != "" {
		return s.DS.Scenario.Day
	}
	if s.DS.Manifest.Day != "" {
		return s.DS.Manifest.Day
	}
	return "2026-12-15"
}

func (s *Server) report(name string) any {
	b, err := os.ReadFile(filepath.Join(s.Cfg.ReportDir, name))
	if err != nil {
		return nil
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return v
}

// incidentAHT: median modelled duration per incident phase from the day dataset.
func (s *Server) incidentAHT() map[string]int {
	by := map[string][]int{}
	for _, c := range s.DS.Day {
		if c.Incident != nil && c.Phase != nil {
			by[*c.Phase] = append(by[*c.Phase], int(c.DurationS))
		}
	}
	out := map[string]int{}
	for k, v := range by {
		out[k] = pipeline.Percentile(v, 0.5)
	}
	return out
}

// --- calls ---

var reID = regexp.MustCompile(`^[a-z]-[0-9]{3,8}$`)

func (s *Server) getCall(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !reID.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "neplatné id hovoru")
		return
	}
	ctx := r.Context()
	ci, err := s.Store.GetCall(ctx, s.Bus.Run(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dc := s.DS.DayCall(id)
	if ci == nil && dc == nil {
		writeErr(w, http.StatusNotFound, "hovor nenalezen")
		return
	}
	var segs []model.Segment
	if ci != nil {
		if segs, err = s.Store.Segments(ctx, ci.Run, id); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	out := map[string]any{"id": id}
	var agentID string
	var cust json.RawMessage
	if ci != nil {
		c := ci.Call
		agentID, cust = c.AgentID, c.Customer
		out["hero"], out["t_start"], out["duration_s"], out["source"] = c.Hero, c.TStart, c.DurationS, c.Source
		out["analysis"], out["analysis_latency_ms"] = ci.Analysis, ci.AnalysisLatencyMS
		out["questions"], out["cluster_id"], out["solution_id"] = c.Questions, c.ClusterID, ci.SolutionID
		out["topic"], out["resolved"] = c.Topic, c.Resolved
	} else {
		agentID = dc.AgentID
		cust, _ = json.Marshal(dc.Customer)
		out["hero"], out["t_start"], out["duration_s"], out["source"] = dc.Hero, dc.TStart, dc.DurationS, "live"
		out["analysis"], out["analysis_latency_ms"] = nil, 0
		out["questions"], out["cluster_id"], out["solution_id"] = dc.Questions, nil, nil
	}
	if out["questions"] == nil {
		out["questions"] = []string{}
	}
	a := s.DS.Agent(agentID)
	out["agent"] = map[string]any{"id": a.ID, "name": a.Name, "short": a.Short}
	out["customer"] = publicCustomer(cust)
	out["audio"] = nil
	if _, err := os.Stat(s.DS.AudioPath(id, ".mp3")); err == nil {
		out["audio"] = map[string]string{"mp3": "/audio/" + id + ".mp3", "peaks": "/audio/" + id + ".peaks.json"}
	}
	plain := make([]map[string]any, 0, len(segs))
	masked := make([]map[string]any, 0, len(segs))
	for _, g := range segs {
		plain = append(plain, map[string]any{"seq": g.Seq, "speaker": g.Speaker, "t0": g.T0, "t1": g.T1, "text": g.Text})
		mt := g.MaskedText
		if mt == "" {
			mt = g.Text
		}
		masked = append(masked, map[string]any{"seq": g.Seq, "speaker": g.Speaker, "t0": g.T0, "t1": g.T1, "text": mt})
	}
	out["segments"], out["masked_segments"] = plain, masked
	writeJSON(w, http.StatusOK, out)
}

func publicCustomer(raw json.RawMessage) map[string]any {
	var c dataset.Customer
	_ = json.Unmarshal(raw, &c)
	return c.Public()
}

func (s *Server) listCalls(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	rows, err := s.Store.ListCalls(r.Context(), s.Bus.Run(), q.Get("cluster"), q.Get("topic"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Question string `json:"question"`
		Scope    string `json:"scope"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "neplatný požadavek")
		return
	}
	if req.Scope != "all" {
		req.Scope = "call"
	}
	id := r.PathValue("id")
	if !reID.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "neplatné id hovoru")
		return
	}
	if room := r.Header.Get("X-Room"); room != "" {
		// Audience question from /join: scope call only, /join limits.
		session := r.Header.Get("X-Session")
		if session == "" {
			session = clientIP(r)
		}
		release, code, msg := s.audienceGate(room, session, req.Question, true)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		defer release()
		req.Scope = "call"
	} else if !s.trusted(r) {
		writeErr(w, http.StatusUnauthorized, "chybí klíč režiséra nebo token místnosti")
		return
	}
	s.RAG.AskCall(r.Context(), id, req.Question, req.Scope, rag.NewSSESink(w))
}

// trusted: local clients, or remote clients with the director key. Requests that came through
// the public tunnel carry Cf-Connecting-Ip.
func (s *Server) trusted(r *http.Request) bool {
	if k := s.Cfg.DirectorKey; k != "" && subtle.ConstantTimeCompare([]byte(k), []byte(r.Header.Get("X-Director-Key"))) == 1 {
		return true
	}
	if r.Header.Get("Cf-Connecting-Ip") != "" {
		return false
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("Cf-Connecting-Ip"); v != "" {
		return v
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

// audienceGate applies the /join limits (plan §8.3). answering=true also takes one of 8 slots.
func (s *Server) audienceGate(room, session, text string, answering bool) (release func(), code int, msg string) {
	release = func() {}
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 300 || session == "" || len(session) > 64 {
		return release, http.StatusBadRequest, "otázka je prázdná nebo delší než 300 znaků"
	}
	if tok := os.Getenv("LINKA_ROOM_TOKEN"); tok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(room)) != 1 {
		return release, http.StatusForbidden, "neplatná místnost"
	}
	s.audMu.Lock()
	defer s.audMu.Unlock()
	if !s.audEnabled {
		return release, http.StatusServiceUnavailable, "otázky z publika jsou teď vypnuté"
	}
	if s.audLast == nil {
		s.audLast, s.audCount = map[string]time.Time{}, map[string]int{}
	}
	key := session
	if answering {
		key = "ask:" + session
	}
	if time.Since(s.audLast[key]) < 5*time.Second || s.audCount[key] >= 20 {
		return release, http.StatusTooManyRequests, "zkuste to za chvíli"
	}
	if answering {
		if s.audAsk == nil {
			s.audAsk = make(chan struct{}, 8)
		}
		select {
		case s.audAsk <- struct{}{}:
			ch := s.audAsk
			release = func() { <-ch }
		default:
			return func() {}, http.StatusTooManyRequests, "moc otázek najednou, zkuste to za chvíli"
		}
	}
	s.audLast[key] = time.Now()
	s.audCount[key]++
	return release, 0, ""
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bot      string        `json:"bot"`
		Messages []llm.Message `json:"messages"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "neplatný požadavek")
		return
	}
	if !s.trusted(r) {
		writeErr(w, http.StatusUnauthorized, "chybí klíč režiséra")
		return
	}
	s.RAG.Chat(r.Context(), req.Bot, req.Messages, rag.NewSSESink(w))
}

// --- runbooks ---

func (s *Server) getRunbook(w http.ResponseWriter, r *http.Request) {
	rb, err := s.Store.Runbook(r.Context(), s.Bus.Run(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rb == nil {
		writeErr(w, http.StatusNotFound, "runbook nenalezen")
		return
	}
	writeJSON(w, http.StatusOK, rb)
}

func (s *Server) approveRunbook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		By string `json:"by"`
	}
	_ = decode(r, &req)
	by := strings.TrimSpace(req.By)
	if by == "" {
		by = "publikum"
	}
	if len([]rune(by)) > 40 {
		by = string([]rune(by)[:40])
	}
	rb, err := s.Proc.ApproveRunbook(r.Context(), r.PathValue("id"), by)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rb == nil {
		writeErr(w, http.StatusNotFound, "runbook nenalezen")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- director ---

func (s *Server) director(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := s.Cfg.DirectorKey
		got := r.Header.Get("X-Director-Key")
		if key == "" {
			// No key configured: only loopback clients may direct (dev).
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() || r.Header.Get("Cf-Connecting-Ip") != "" {
				writeErr(w, http.StatusForbidden, "director key not configured")
				return
			}
		} else if subtle.ConstantTimeCompare([]byte(key), []byte(got)) != 1 {
			writeErr(w, http.StatusUnauthorized, "neplatný klíč")
			return
		}
		h(w, r)
	}
}

func (s *Server) beat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Index *int `json:"index"`
		Delta int  `json:"delta"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "neplatný požadavek")
		return
	}
	if req.Index == nil && req.Delta == 0 {
		req.Delta = 1
	}
	if err := s.Runner.Beat(req.Index, req.Delta); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.Runner.Status())
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if _, err := s.Runner.Reset(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audMu.Lock()
	s.audSeq, s.audLast, s.audCount = 0, nil, nil
	s.audMu.Unlock()
	writeJSON(w, http.StatusOK, s.Runner.Status())
}

func (s *Server) replay(w http.ResponseWriter, r *http.Request) {
	s.Runner.Replay()
	writeJSON(w, http.StatusOK, s.Runner.Status())
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st := s.Runner.Status()
	s.audMu.Lock()
	st["audience_enabled"] = s.audEnabled
	s.audMu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) audience(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool  `json:"enabled"`
		QID     string `json:"qid"`
		Action  string `json:"action"`
		Text    string `json:"text"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "neplatný požadavek")
		return
	}
	if req.Enabled != nil {
		s.audMu.Lock()
		s.audEnabled = *req.Enabled
		s.audMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": *req.Enabled})
		return
	}
	status := map[string]string{"show": "shown", "hide": "queued", "answer": "answered"}[req.Action]
	if req.QID == "" || status == "" {
		writeErr(w, http.StatusBadRequest, "chybí qid nebo action")
		return
	}
	s.Bus.Publish("audience.question", "", events.M{"qid": req.QID, "text": req.Text, "session": "", "status": status})
	w.WriteHeader(http.StatusNoContent)
}

// joinAsk accepts an audience question (limits plan §8.3: 300 chars, 1 per 5 s, 20 per session).
func (s *Server) joinAsk(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Room    string `json:"room"`
		Session string `json:"session"`
		Text    string `json:"text"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "neplatný požadavek")
		return
	}
	text := strings.TrimSpace(req.Text)
	if _, code, msg := s.audienceGate(req.Room, req.Session, text, false); code != 0 {
		writeErr(w, code, msg)
		return
	}
	s.audMu.Lock()
	s.audSeq++
	qid := "q-" + strconv.Itoa(s.audSeq)
	s.audMu.Unlock()
	s.Bus.Publish("audience.question", "", events.M{"qid": qid, "text": text, "session": req.Session, "status": "queued"})
	writeJSON(w, http.StatusOK, map[string]string{"qid": qid})
}

// --- files ---

var reAudio = regexp.MustCompile(`^([a-z]-[0-9]{3,8})\.(mp3|peaks\.json)$`)

func (s *Server) audio(w http.ResponseWriter, r *http.Request) {
	m := reAudio.FindStringSubmatch(r.PathValue("file"))
	if m == nil {
		http.NotFound(w, r)
		return
	}
	p := s.DS.AudioPath(m[1], "."+m[2])
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if m[2] == "mp3" {
		w.Header().Set("Content-Type", "audio/mpeg")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f) // handles Range
}

// replayBundle serves the current offline bundle for "Přepnout na záznam".
func (s *Server) replayBundle() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Cfg.BundleDir == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.FileServer(http.Dir(s.Cfg.BundleDir)).ServeHTTP(w, r)
	})
}

// static serves the embedded SvelteKit build with SPA fallback.
func (s *Server) static() http.Handler {
	if s.Web == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, http.StatusNotFound, "web build není vložený (viz docs/build.md)")
		})
	}
	return StaticHandler(s.Web)
}

// StaticHandler serves files from fsys; unknown paths without extension fall back to
// <path>.html, 200.html, then index.html. Also used by `linka offline`.
func StaticHandler(fsys fs.FS) http.Handler {
	fileSrv := http.FileServerFS(fsys)
	exists := func(p string) bool {
		st, err := fs.Stat(fsys, p)
		return err == nil && !st.IsDir()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" || p == "." {
			p = "index.html"
		}
		if exists(p) {
			if strings.HasPrefix(p, "_app/immutable/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileSrv.ServeHTTP(w, r)
			return
		}
		for _, c := range []string{p + ".html", p + "/index.html", "200.html", "index.html"} {
			if exists(c) {
				if path.Ext(p) != "" && c != p+".html" {
					break // missing asset: 404, not the SPA shell
				}
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/" + c
				if c == "index.html" {
					r2.URL.Path = "/"
				}
				fileSrv.ServeHTTP(w, r2)
				return
			}
		}
		http.NotFound(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		h.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/events" {
			slog.Debug("http", "method", r.Method, "path", r.URL.Path, "code", sw.code, "ms", time.Since(start).Milliseconds())
		}
	})
}

// SortedKeys is a small helper for deterministic output.
func SortedKeys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}
