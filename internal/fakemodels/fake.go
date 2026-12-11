// Package fakemodels is a deterministic stand-in for the model endpoints (chat, embeddings,
// Whisper, DCGM) used by tests and for UI development without the GPU window.
// Its outputs are crude heuristics, never demo content.
package fakemodels

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const Dim = 1024

// Handler serves /v1/chat/completions, /v1/embeddings, /v1/audio/transcriptions, /v1/models,
// /health and /metrics.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "fake"}}})
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("OK")) })
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "# HELP x\nDCGM_FI_DEV_GPU_UTIL{gpu=\"0\"} 37\nDCGM_FI_DEV_FB_USED{gpu=\"0\"} 41267\nDCGM_FI_DEV_FB_FREE{gpu=\"0\"} 4800\nDCGM_FI_DEV_POWER_USAGE{gpu=\"0\"} 181.5\n")
	})
	mux.HandleFunc("POST /v1/embeddings", embeddings)
	mux.HandleFunc("POST /v1/chat/completions", chat)
	mux.HandleFunc("POST /v1/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(32 << 20)
		json.NewEncoder(w).Encode(map[string]string{"text": "Dobrý den, nejde mi internet."})
	})
	return mux
}

func embeddings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input []string `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	data := make([]map[string]any, len(req.Input))
	for i, t := range req.Input {
		data[i] = map[string]any{"index": i, "embedding": Vector(t)}
	}
	json.NewEncoder(w).Encode(map[string]any{"data": data})
}

var reQuery = regexp.MustCompile(`(?s)^Instruct:.*?\nQuery: `)

// Vector is a hashed bag of word stems: texts sharing words are close.
func Vector(text string) []float32 {
	text = reQuery.ReplaceAllString(text, "")
	v := make([]float32, Dim)
	for _, w := range Words(text) {
		r := []rune(w)
		if len(r) < 3 || stop[w] {
			continue
		}
		if len(r) > 5 {
			w = string(r[:5])
		}
		h := fnv.New32a()
		h.Write([]byte(w))
		x := h.Sum32()
		v[x%Dim] += 1
		v[(x/Dim)%Dim] += 0.5
	}
	var s float64
	for _, x := range v {
		s += float64(x * x)
	}
	if s == 0 {
		v[0] = 1
		return v
	}
	n := float32(1 / math.Sqrt(s))
	for i := range v {
		v[i] *= n
	}
	return v
}

var stop = map[string]bool{"dobry": true, "den": true, "jak": true, "vam": true, "mohu": true, "pomoci": true, "dekuji": true, "prosim": true,
	"jiskra": true, "mobil": true, "telefonu": true, "the": true, "tak": true, "uz": true, "mam": true, "jsem": true, "nebo": true}

// Words lowercases, strips diacritics and splits.
func Words(s string) []string {
	t := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range t {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

type chatReq struct {
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Stream         bool `json:"stream"`
	ResponseFormat *struct {
		Type       string `json:"type"`
		JSONSchema *struct {
			Name string `json:"name"`
		} `json:"json_schema"`
	} `json:"response_format"`
}

func chat(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req chatReq
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	name := ""
	if req.ResponseFormat != nil && req.ResponseFormat.JSONSchema != nil {
		name = req.ResponseFormat.JSONSchema.Name
	}
	user := ""
	system := ""
	for _, m := range req.Messages {
		if m.Role == "user" {
			user = m.Content
		}
		if m.Role == "system" {
			system = m.Content
		}
	}
	var content string
	switch {
	case name == "CallAnalysis" || strings.Contains(system, "analytik zákaznické linky"):
		content = analysis(user)
	case name == "Runbook":
		content = runbook(user)
	case name == "Incident":
		content = incident(user)
	case name == "LiveState":
		content = `{"topic":"internet_porucha","issue_signature":"nejde internet","sentiment":-1}`
	default:
		src := user
		if i := strings.Index(system, "Zdroje:"); i >= 0 {
			src += "\n" + system[i:]
		}
		content = answer(src)
	}
	if req.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		for _, tok := range strings.SplitAfter(content, " ") {
			b, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]string{"content": tok}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			if f != nil {
				f.Flush()
			}
			time.Sleep(2 * time.Millisecond)
		}
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d}}\n\ndata: [DONE]\n\n", len(body)/4, len(content)/4)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}},
		"usage":   map[string]int{"prompt_tokens": len(body) / 4, "completion_tokens": len(content) / 4},
	})
}

var reLine = regexp.MustCompile(`(?m)^\[s(\d+)\] (Operátor|Zákazník): (.*)$`)

type line struct {
	seq   int
	agent bool
	text  string
}

func parseTranscript(s string) []line {
	var out []line
	for _, m := range reLine.FindAllStringSubmatch(s, -1) {
		var n int
		fmt.Sscanf(m[1], "%d", &n)
		out = append(out, line{n, m[2] == "Operátor", m[3]})
	}
	return out
}

func firstWords(s string, n int) string {
	f := strings.Fields(s)
	if len(f) > n {
		f = f[:n]
	}
	return strings.TrimRight(strings.Join(f, " "), ".,!?")
}

var reName = regexp.MustCompile(`(?:tady|jmenuji se|jsem) (\p{Lu}\p{Ll}+ \p{Lu}\p{Ll}+)`)

func analysis(user string) string {
	lines := parseTranscript(user)
	var firstCust, all string
	var steps []string
	resolved := false
	var pii []map[string]any
	for i, l := range lines {
		all += " " + l.text
		if !l.agent && firstCust == "" {
			firstCust = l.text
		}
		low := strings.ToLower(l.text)
		if l.agent && i > 1 && i < len(lines)-1 && len(steps) < 6 && regexp.MustCompile(`přepn|restart|zapněte|aktivuj|zablokuj|vysvětl|změň|změn|posílám|ověř|zapojen|přepnu`).MatchString(low) {
			steps = append(steps, firstWords(l.text, 16)+".")
		}
		if !l.agent && regexp.MustCompile(`funguje|jede|jde|svítí zeleně|mám to|beru`).MatchString(low) && !strings.Contains(low, "nejde") && !strings.Contains(low, "nefunguje") {
			resolved = true
		}
		for _, m := range reName.FindAllStringSubmatch(l.text, -1) {
			pii = append(pii, map[string]any{"seq": l.seq, "type": "name", "text": m[1]})
		}
	}
	if len(steps) == 0 {
		resolved = false
	}
	topic := "ostatni"
	low := strings.ToLower(all)
	for _, kv := range [][2]string{{"modem", "internet_porucha"}, {"internet", "internet_porucha"}, {"faktur", "vyuctovani"},
		{"roaming", "roaming"}, {"zahraničí", "roaming"}, {"tarif", "tarif"}, {"data", "tarif"}, {"esim", "sim_esim"}, {"prodejn", "ostatni"}} {
		if strings.Contains(low, kv[0]) {
			topic = kv[1]
			break
		}
	}
	rt := "unresolved"
	if resolved {
		rt = "fixed_on_call"
	}
	seq := func(i int) any {
		if i < len(lines) {
			return lines[i].seq
		}
		return nil
	}
	qa := []map[string]any{}
	for i, it := range []string{"greeting", "identity_check", "empathy", "clear_steps", "recap", "closing"} {
		qa = append(qa, map[string]any{"item": it, "pass": it != "identity_check", "evidence_seq": seq(i)})
	}
	a := map[string]any{
		"summary": "Zákazník volal: " + firstWords(firstCust, 20) + ".", "topic": topic,
		"issue_signature": firstWords(strings.TrimPrefix(firstCust, "Dobrý den, "), 12),
		"symptoms":        []string{firstWords(firstCust, 8)}, "products": []string{}, "device": nil, "firmware": nil,
		"resolved": resolved, "resolution_type": rt, "resolution_steps": nonNil(steps), "root_cause": nil,
		"sentiment": map[string]any{"start": -1, "end": map[bool]int{true: 1, false: -1}[resolved], "turning_point_seq": nil},
		"qa":        qa, "next_action": "Žádná.", "crm_note": firstWords(firstCust, 20), "followup_sms": nil, "pii": nonNilM(pii),
	}
	if strings.Contains(all, "WX-300") {
		a["device"] = "WX-300"
	}
	b, _ := json.Marshal(a)
	return string(b)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilM(s []map[string]any) []map[string]any {
	if s == nil {
		return []map[string]any{}
	}
	return s
}

var reHovor = regexp.MustCompile(`(?m)^Hovor (\S+)$`)
var reStep = regexp.MustCompile(`(?m)^\d+\. (.*)$`)

func runbook(user string) string {
	ids := reHovor.FindAllStringSubmatch(user, -1)
	var src []string
	for _, m := range ids {
		src = append(src, m[1])
	}
	seen := map[string]bool{}
	var steps []map[string]any
	for _, m := range reStep.FindAllStringSubmatch(user, -1) {
		if !seen[m[1]] && len(steps) < 5 {
			seen[m[1]] = true
			steps = append(steps, map[string]any{"text": m[1], "sources": src[:1]})
		}
	}
	b, _ := json.Marshal(map[string]any{"title": "Postup pro nový případ", "applies_when": []string{"Zákazník hlásí stejný problém"},
		"steps": steps, "verify": "Ověřte se zákazníkem, že služba funguje.", "escalate_when": "Postup nepomůže.",
		"customer_message": "Známe příčinu potíží a umíme je vyřešit na dálku."})
	return string(b)
}

var reCount = regexp.MustCompile(`Počet hovorů: (\d+)`)

func incident(user string) string {
	n := "několik"
	if m := reCount.FindStringSubmatch(user); m != nil {
		n = m[1]
	}
	b, _ := json.Marshal(map[string]string{"title": "Nový incident", "explanation": "Volalo " + n + " zákazníků se stejným problémem."})
	return string(b)
}

var reAnyRef = regexp.MustCompile(`\[(s\d+|H-[A-Za-z0-9-]+|RB-\d+|KB-[A-Za-z0-9-]+)\]`)

func answer(ctx string) string {
	refs := reAnyRef.FindAllString(ctx, 2)
	if len(refs) == 0 {
		return "V hovoru to nezaznělo."
	}
	return "Podle zdrojů jde o známý postup " + strings.Join(refs, " ") + "."
}
