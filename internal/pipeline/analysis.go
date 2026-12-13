package pipeline

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"linka/internal/llm"
	"linka/internal/model"
)

// analysisSchema is a copy of contracts/analysis.schema.json (a test keeps them equal).
//
//go:embed analysis.schema.json
var analysisSchemaRaw []byte

// AnalysisSchema returns the schema prepared for response_format (without $schema/title keys).
func AnalysisSchema() json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal(analysisSchemaRaw, &m); err != nil {
		panic(err)
	}
	delete(m, "$schema")
	delete(m, "title")
	b, _ := json.Marshal(m)
	return b
}

var qaItems = []string{"greeting", "identity_check", "empathy", "clear_steps", "recap", "closing"}

const analysisSystem = `Jsi analytik zákaznické linky operátora Jiskra Mobil. Dostaneš přepis hovoru, každá replika má číslo [sN].
Vrať jen JSON podle schématu. Co v přepisu není, nevyplňuj (použij null nebo prázdný seznam).
Piš česky, krátké věty.
- summary: nejvýš 60 slov.
- topic: jedno téma ze seznamu.
- issue_signature: nejvýš 12 slov, co zákazník hlásí (příznak) + služba nebo zařízení + okolnost, bez jmen a čísel zákazníka. Nepiš příčinu ani řešení, ty patří do root_cause a resolution_steps. Příklad: „nejde internet ani TV, modem WX-300 bliká oranžově“.
- symptoms: nejvýš 3 krátké formulace slovy zákazníka.
- resolved: true jen když byl problém během hovoru skutečně vyřešen nebo zodpovězen.
- resolution_steps: jen zásahy, které vedly k vyřešení, jako pokyny kolegovi v rozkazovacím způsobu, každý nejvýš 18 slov. Obvykle stačí 1 až 4, nejvýš 6. Nepiš ověření totožnosti, pozdrav, empatii ani kroky, které nepomohly. Když se problém nevyřešil, vrať prázdný seznam.
- sentiment: nálada zákazníka na začátku a na konci od -2 do 2, turning_point_seq = číslo repliky, kde se nálada obrátila.
- qa: přesně 6 položek v pořadí greeting, identity_check, empathy, clear_steps, recap, closing. U každé uveď číslo repliky jako důkaz (evidence_seq). identity_check splní jen ověření totožnosti dřív, než operátor sdělí nebo změní cokoli o službě zákazníka.
- crm_note: nejvýš 40 slov. followup_sms: nejvýš 160 znaků nebo null.
- pii: každý osobní údaj zákazníka (jméno, telefon, zákaznické číslo, datum narození, adresa, e-mail) s číslem repliky a přesným textem z přepisu.`

// TranscriptText renders segments as "[sN] Operátor: …" lines.
func TranscriptText(segs []model.Segment, masked bool) string {
	var b strings.Builder
	for _, g := range segs {
		who := "Zákazník"
		if g.Speaker == "agent" {
			who = "Operátor"
		}
		text := g.Text
		if masked && g.MaskedText != "" {
			text = g.MaskedText
		}
		fmt.Fprintf(&b, "[s%d] %s: %s\n", g.Seq, who, text)
	}
	return b.String()
}

// AnalysisResult carries the analysis and its cost.
type AnalysisResult struct {
	Analysis  *model.Analysis
	Latency   time.Duration
	TokensIn  int
	TokensOut int
}

// Analyze runs the call analysis (temperature 0, seed 7, json_schema); the retry changes the
// seed and raises the token limit, because an identical request fails identically.
func (p *Processor) Analyze(ctx context.Context, segs []model.Segment, prio llm.Priority) (*AnalysisResult, error) {
	if len(segs) == 0 {
		return nil, errors.New("analyze: empty transcript")
	}
	user := "Témata: " + strings.Join(p.TopicIDs, ", ") + "\n\nPřepis:\n" + TranscriptText(segs, false)
	req := llm.Request{
		Messages:    []llm.Message{{Role: "system", Content: analysisSystem}, {Role: "user", Content: user}},
		Temperature: 0, Seed: llm.Ptr(7), MaxTokens: 1500,
		JSONSchema: p.schema, SchemaName: "CallAnalysis", Priority: prio,
	}
	if p.BatchJSONObject && prio == llm.Batch {
		req.JSONSchema = nil
		req.JSONObject = true
		req.Messages[0].Content += "\n\nSchéma JSON:\n" + string(p.schema)
	}
	start := time.Now()
	var lastErr error
	res := &AnalysisResult{}
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := p.LLM.Chat(ctx, req)
		if err != nil {
			return nil, err
		}
		res.TokensIn += resp.Usage.PromptTokens
		res.TokensOut += resp.Usage.CompletionTokens
		a, err := ParseAnalysis(resp.Content, p.TopicIDs, segs)
		if err == nil {
			res.Analysis = a
			res.Latency = time.Since(start)
			return res, nil
		}
		lastErr = fmt.Errorf("%w (finish_reason %s, %d tokens)", err, resp.FinishReason, resp.Usage.CompletionTokens)
		req.Seed, req.Temperature, req.MaxTokens = llm.Ptr(8), 0.3, 2200
		// Fall back to the strict schema on retry.
		req.JSONSchema, req.JSONObject = p.schema, false
	}
	return nil, fmt.Errorf("analysis invalid: %w", lastErr)
}

// ParseAnalysis decodes and normalizes the model output to the contract.
func ParseAnalysis(content string, topics []string, segs []model.Segment) (*model.Analysis, error) {
	content = strings.TrimSpace(content)
	if i := strings.Index(content, "{"); i > 0 {
		content = content[i:]
	}
	if j := strings.LastIndex(content, "}"); j >= 0 && j < len(content)-1 {
		content = content[:j+1]
	}
	var a model.Analysis
	if err := json.Unmarshal([]byte(content), &a); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if a.Summary == "" || a.IssueSignature == "" {
		return nil, errors.New("missing summary or issue_signature")
	}
	if !contains(topics, a.Topic) {
		a.Topic = "ostatni"
	}
	switch a.ResolutionType {
	case "fixed_on_call", "escalated", "callback", "unresolved", "info_only":
	default:
		if a.Resolved {
			a.ResolutionType = "fixed_on_call"
		} else {
			a.ResolutionType = "unresolved"
		}
	}
	a.Symptoms = capList(a.Symptoms, 3)
	a.Products = capList(a.Products, 4)
	a.ResolutionSteps = capList(dropRoutineSteps(a.ResolutionSteps), 6)
	a.Sentiment.Start = clamp(a.Sentiment.Start, -2, 2)
	a.Sentiment.End = clamp(a.Sentiment.End, -2, 2)
	valid := map[int]bool{}
	for _, g := range segs {
		valid[g.Seq] = true
	}
	if a.Sentiment.TurningPointSeq != nil && !valid[*a.Sentiment.TurningPointSeq] {
		a.Sentiment.TurningPointSeq = nil
	}
	// QA: exactly the six items in fixed order; missing items fail without evidence.
	byItem := map[string]model.QAItem{}
	for _, q := range a.QA {
		if _, ok := byItem[q.Item]; !ok {
			byItem[q.Item] = q
		}
	}
	a.QA = a.QA[:0]
	for _, it := range qaItems {
		q, ok := byItem[it]
		if !ok {
			q = model.QAItem{Item: it}
		}
		if q.EvidenceSeq != nil && !valid[*q.EvidenceSeq] {
			q.EvidenceSeq = nil
		}
		a.QA = append(a.QA, q)
	}
	var pii []model.PII
	for _, x := range a.PII {
		if strings.TrimSpace(x.Text) != "" && len(pii) < 12 {
			pii = append(pii, x)
		}
	}
	a.PII = pii
	if a.PII == nil {
		a.PII = []model.PII{}
	}
	if a.FollowupSMS != nil && len([]rune(*a.FollowupSMS)) > 160 {
		s := string([]rune(*a.FollowupSMS)[:160])
		a.FollowupSMS = &s
	}
	return &a, nil
}

// routineStep matches steps every call has (identity check, greeting, empathy); they are not a fix.
var routineStep = regexp.MustCompile(`(?i)totožnost|identit|pozdrav|rozlouč|empati`)

func dropRoutineSteps(l []string) []string {
	out := l[:0:0]
	for _, s := range l {
		if !routineStep.MatchString(s) {
			out = append(out, s)
		}
	}
	return out
}

func capList(l []string, n int) []string {
	out := make([]string, 0, len(l))
	for _, s := range l {
		if s = strings.TrimSpace(s); s != "" && len(out) < n {
			out = append(out, s)
		}
	}
	return out
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
