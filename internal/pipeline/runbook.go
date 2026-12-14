package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"linka/internal/events"
	"linka/internal/llm"
	"linka/internal/model"
	"linka/internal/store"
)

var jsonMarshal = json.Marshal

const (
	incidentMinCalls  = 5
	incidentWindowS   = 1800
	runbookFirstAt    = 1 // live 14.12.: with 2 the wave got its 2nd resolved call only after the approval beat (B7)
	runbookEvery      = 3
	runbookMaxVersion = 3
)

// needsRunbook reports whether an emerging cluster should get a (new) runbook version.
// It marks the cluster as drafting when true.
func (p *Processor) needsRunbook(rs *RunState, clusterID string) bool {
	need := false
	rs.Clusters.With(func() {
		cl := rs.Clusters.byID[clusterID]
		// Only incident clusters get a runbook: drafting one for every small emerging cluster
		// floods the stage with RB-n cards and loads the model during the wave.
		if cl == nil || cl.Status != "emerging" || cl.RunbookApproved || cl.IncidentID == nil {
			return
		}
		switch {
		case cl.RunbookVersion == 0 && cl.Resolved >= runbookFirstAt:
			need = true
		case cl.RunbookVersion > 0 && cl.RunbookVersion < runbookMaxVersion && cl.Resolved >= cl.RunbookAtCount+runbookEvery:
			need = true
		}
	})
	if !need {
		return false
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.drafting[clusterID] {
		return false
	}
	rs.drafting[clusterID] = true
	return true
}

var runbookSchema = json.RawMessage(`{"type":"object","additionalProperties":false,
 "required":["title","applies_when","steps","verify","escalate_when","customer_message"],
 "properties":{
  "title":{"type":"string","maxLength":100},
  "applies_when":{"type":"array","maxItems":4,"items":{"type":"string","maxLength":120}},
  "steps":{"type":"array","minItems":1,"maxItems":7,"items":{"type":"object","additionalProperties":false,"required":["text","sources"],
    "properties":{"text":{"type":"string","maxLength":160},"sources":{"type":"array","maxItems":6,"items":{"type":"string","maxLength":20}}}}},
  "verify":{"type":"string","maxLength":200},
  "escalate_when":{"type":"string","maxLength":200},
  "customer_message":{"type":"string","maxLength":300}}}`)

const runbookSystem = `Jsi vedoucí týmu podpory operátora Jiskra Mobil. Z vyřešených hovorů napiš runbook pro kolegy.
Vrať jen JSON podle schématu. Piš česky, krátké věty, kroky v rozkazovacím způsobu.
Použij jen kroky doložené aspoň jedním zdrojovým hovorem; u každého kroku uveď id zdrojových hovorů (sources).
Kroky, které nepomohly, nepiš. Žádná jména ani čísla zákazníků.
customer_message je krátká zpráva pro zákazníky (vykání), bez interních názvů nástrojů.`

// draftRunbook drafts a runbook version for a cluster and emits runbook.drafted.
func (p *Processor) draftRunbook(ctx context.Context, rs *RunState, clusterID string) (tin, tout int) {
	defer func() {
		rs.mu.Lock()
		delete(rs.drafting, clusterID)
		rs.mu.Unlock()
	}()
	calls, err := p.Store.ResolvedClusterCalls(ctx, rs.Run, clusterID, 12)
	if err != nil || len(calls) < runbookFirstAt {
		logErr("runbook input", err, "cluster", clusterID)
		return 0, 0
	}
	var label string
	var version, resolvedNow int
	var rbID string
	rs.Clusters.With(func() {
		cl := rs.Clusters.byID[clusterID]
		label = cl.Label
		version = cl.RunbookVersion + 1
		resolvedNow = cl.Resolved
		rbID = cl.RunbookID
	})
	if rbID == "" {
		rs.mu.Lock()
		rs.runbookSeq++
		rbID = fmt.Sprintf("RB-%d", rs.runbookSeq)
		rs.mu.Unlock()
	}
	var in strings.Builder
	ids := map[string]bool{}
	for _, c := range calls {
		ids[c.CallID] = true
		a := c.Analysis
		m := NewMasker(nil, a.PII)
		ma := m.Analysis(&a)
		fmt.Fprintf(&in, "Hovor %s\nProblém: %s\nPříznaky: %s\nZařízení: %s %s\nKroky:\n", c.CallID, ma.IssueSignature,
			strings.Join(ma.Symptoms, "; "), model.Str(a.Device), model.Str(a.Firmware))
		for i, s := range ma.ResolutionSteps {
			fmt.Fprintf(&in, "%d. %s\n", i+1, s)
		}
		in.WriteString("\n")
	}
	rb := &model.Runbook{RunbookID: rbID, Version: version, ClusterID: clusterID}
	resp, err := p.LLM.Chat(ctx, llm.Request{
		Messages: []llm.Message{{Role: "system", Content: runbookSystem},
			{Role: "user", Content: "Případ: " + label + "\n\nVyřešené hovory:\n" + in.String()}},
		Temperature: 0, Seed: llm.Ptr(7), MaxTokens: 700, JSONSchema: runbookSchema, SchemaName: "Runbook", Priority: llm.PostCall,
	})
	ok := false
	if err == nil {
		tin, tout = resp.Usage.PromptTokens, resp.Usage.CompletionTokens
		var out model.Runbook
		if jerr := json.Unmarshal([]byte(resp.Content), &out); jerr == nil {
			rb.Title, rb.AppliesWhen, rb.Verify, rb.EscalateWhen, rb.CustomerMessage =
				out.Title, out.AppliesWhen, out.Verify, out.EscalateWhen, out.CustomerMessage
			for _, s := range out.Steps {
				var src []string
				for _, id := range s.Sources {
					if ids[id] {
						src = append(src, id)
					}
				}
				if len(src) > 0 && strings.TrimSpace(s.Text) != "" {
					rb.Steps = append(rb.Steps, model.RunbookStep{Text: s.Text, Sources: src})
				}
			}
			ok = len(rb.Steps) > 0 && rb.Title != ""
		} else {
			err = jerr
		}
	}
	if !ok {
		logErr("runbook llm", err, "cluster", clusterID)
		rb = templateRunbook(rbID, version, clusterID, label, calls)
	}
	if rb.AppliesWhen == nil {
		rb.AppliesWhen = []string{}
	}
	if err := p.Store.InsertRunbook(ctx, rs.Run, rb); err != nil {
		logErr("store runbook", err)
		return
	}
	rs.Clusters.With(func() {
		cl := rs.Clusters.byID[clusterID]
		cl.RunbookID, cl.RunbookVersion, cl.RunbookAtCount = rbID, version, resolvedNow
	})
	if rs != p.State() {
		return // run was reset meanwhile
	}
	p.publish("runbook.drafted", "", rb)
	return
}

// templateRunbook builds a runbook from the most frequent steps when the LLM fails.
func templateRunbook(id string, version int, clusterID, label string, calls []store.ClusterCall) *model.Runbook {
	type stepSrc struct {
		text    string
		sources []string
	}
	var steps []*stepSrc
	seen := map[string]*stepSrc{}
	for _, c := range calls {
		for _, s := range c.Analysis.ResolutionSteps {
			k := strings.ToLower(strings.TrimSpace(s))
			if st, ok := seen[k]; ok {
				st.sources = append(st.sources, c.CallID)
				continue
			}
			st := &stepSrc{text: s, sources: []string{c.CallID}}
			seen[k] = st
			steps = append(steps, st)
		}
	}
	sort.SliceStable(steps, func(i, j int) bool { return len(steps[i].sources) > len(steps[j].sources) })
	rb := &model.Runbook{RunbookID: id, Version: version, ClusterID: clusterID, Title: label,
		AppliesWhen: []string{label}, Verify: "Ověřte se zákazníkem, že služba funguje.",
		EscalateWhen: "Postup nepomůže.", CustomerMessage: "Známe příčinu potíží a umíme je vyřešit. Spojte se s námi, prosím."}
	for i, s := range steps {
		if i >= 6 {
			break
		}
		rb.Steps = append(rb.Steps, model.RunbookStep{Text: s.text, Sources: s.sources})
	}
	return rb
}

// ApproveRunbook publishes the latest version: solutions(runbook, verified) + public KB chunk.
func (p *Processor) ApproveRunbook(ctx context.Context, id, by string) (*model.Runbook, error) {
	rs := p.State()
	rb, err := p.Store.Runbook(ctx, rs.Run, id)
	if err != nil || rb == nil {
		return nil, err
	}
	if err := p.Store.ApproveRunbook(ctx, rs.Run, id, rb.Version, by); err != nil {
		return nil, err
	}
	steps := make([]string, len(rb.Steps))
	for i, s := range rb.Steps {
		steps[i] = s.Text
	}
	st, _ := p.Bus.Scene()
	solText := model.SolutionText(rb.Title, rb.AppliesWhen)
	pub := rb.Title + "\n" + rb.CustomerMessage + "\nKdy: " + strings.Join(rb.AppliesWhen, "; ") +
		"\nPostup podpory: " + strings.Join(steps, " ") + "\nOvěření: " + rb.Verify
	vs, err := p.Emb.Embed(ctx, []string{solText, pub})
	if err != nil {
		return nil, err
	}
	so := &model.Solution{ID: "sol-" + id, SourceType: "runbook", SourceID: id, Title: rb.Title, IssueSignature: rb.Title,
		Symptoms: rb.AppliesWhen, Steps: steps, ResolvedST: st, ClusterID: &rb.ClusterID, Verified: true, Public: true, Embedding: vs[0]}
	if err := p.Store.UpsertSolution(ctx, rs.Run, so); err != nil {
		return nil, err
	}
	if err := p.Store.ReplaceKBChunks(ctx, rs.Run, id, "public", rb.Title, st, []model.Chunk{{Kind: "runbook", Text: pub, Embedding: vs[1]}}); err != nil {
		return nil, err
	}
	rs.Clusters.With(func() {
		if cl := rs.Clusters.byID[rb.ClusterID]; cl != nil {
			cl.RunbookApproved = true
		}
	})
	rb.ApprovedBy = &by
	p.publish("runbook.approved", "", events.M{"runbook_id": id, "version": rb.Version, "by": by})
	return rb, nil
}

// --- incident ---

// incidentUpdateEveryS limits re-emission of incident.detected (events.md 1.1).
const incidentUpdateEveryS = 30

// maybeIncident emits incident.detected for an emerging cluster with >= 5 calls in the last
// 30 scenario minutes and no KB article or runbook covering it (plan §7.4). Later count changes
// re-emit it with the same incident_id, at most once per 30 s of scenario time.
func (p *Processor) maybeIncident(ctx context.Context, rs *RunState, clusterID string, st float64) {
	first, update := false, false
	var centroid []float32
	var label string
	rs.Clusters.With(func() {
		cl := rs.Clusters.byID[clusterID]
		if cl == nil || cl.Status != "emerging" || cl.IncidentSuppressed || cl.IncidentInflight {
			return
		}
		label = cl.Label
		if cl.IncidentID != nil {
			if cl.Count != cl.IncidentCount && st-cl.IncidentLastST >= incidentUpdateEveryS {
				cl.IncidentInflight = true
				update = true
			}
			return
		}
		if cl.RunbookApproved || cl.RecentCount(st, incidentWindowS) < incidentMinCalls {
			return
		}
		cl.IncidentInflight = true
		centroid = append([]float32(nil), cl.Centroid...)
		first = true
	})
	if update {
		go p.emitIncident(context.WithoutCancel(ctx), rs, clusterID, label, st)
		return
	}
	if !first {
		return
	}
	// Covered by KB/runbook? Then it is not a new incident.
	if sols, err := p.Store.SearchSolutions(ctx, rs.Run, centroid, 5); err == nil {
		for _, s := range sols {
			if (s.SourceType == "kb" || s.SourceType == "runbook") && s.Cos >= p.Cfg.Cluster.TauCluster {
				rs.Clusters.With(func() {
					cl := rs.Clusters.byID[clusterID]
					cl.IncidentSuppressed, cl.IncidentInflight = true, false
				})
				return
			}
		}
	}
	rs.mu.Lock()
	rs.incidentSeq++
	id := fmt.Sprintf("inc-%d", rs.incidentSeq)
	rs.mu.Unlock()
	rs.Clusters.With(func() { rs.Clusters.byID[clusterID].IncidentID = &id })
	go p.emitIncident(context.WithoutCancel(ctx), rs, clusterID, label, st)
}

func (p *Processor) emitIncident(ctx context.Context, rs *RunState, clusterID, label string, st float64) {
	var incID string
	rs.Clusters.With(func() { incID = *rs.Clusters.byID[clusterID].IncidentID })
	defer rs.Clusters.With(func() { rs.Clusters.byID[clusterID].IncidentInflight = false })
	aff, err := p.Store.ClusterAffected(ctx, rs.Run, clusterID)
	if err != nil {
		logErr("incident affected", err)
		return
	}
	row := rs.Clusters.Snapshot(clusterID)
	logErr("persist cluster", p.Store.UpsertCluster(ctx, rs.Run, &row))
	title, expl := p.explainIncident(ctx, label, aff)
	regions := aff.Regions
	if regions == nil {
		regions = []string{}
	}
	if rs != p.State() {
		return // run was reset meanwhile
	}
	rs.Clusters.With(func() {
		cl := rs.Clusters.byID[clusterID]
		cl.IncidentCount, cl.IncidentLastST = aff.Count, st
	})
	p.publish("incident.detected", "", events.M{
		"incident_id": incID, "cluster_id": clusterID, "title": title, "explanation": expl,
		"affected": events.M{"device": aff.Device, "firmware": aff.Firmware, "regions": regions,
			"device_share": aff.DeviceShare, "firmware_share": aff.FirmwareShare},
		"first_seen_st": aff.FirstSeenST, "count": aff.Count,
	})
}

const incidentSystem = `Jsi analytik dispečinku operátora Jiskra Mobil. Ze souhrnných čísel napiš titulek (nejvýš 8 slov) a vysvětlení incidentu (2–3 věty), česky.
Používej jen čísla ze vstupu, žádná jiná čísla nepiš. Podíly piš jako procenta ze vstupu. Vrať JSON {"title": "...", "explanation": "..."}.`

// IncidentFacts renders the SQL aggregates as the only allowed numbers.
func IncidentFacts(label string, a *store.Affected) (string, []string) {
	clock := func(st float64) string {
		s := int(st)
		return fmt.Sprintf("%d:%02d", s/3600, (s%3600)/60)
	}
	pct := func(f float64) string { return strconv.Itoa(int(math.Round(f * 100))) }
	var b strings.Builder
	allowed := []string{}
	add := func(line string, nums ...string) {
		b.WriteString(line + "\n")
		allowed = append(allowed, nums...)
	}
	add("Případ: "+label, numbersIn(label)...)
	add(fmt.Sprintf("Počet hovorů: %d", a.Count), strconv.Itoa(a.Count))
	add(fmt.Sprintf("Vyřešeno: %d", a.Resolved), strconv.Itoa(a.Resolved))
	add("První hovor: "+clock(a.FirstSeenST), numbersIn(clock(a.FirstSeenST))...)
	if a.Device != nil {
		add(fmt.Sprintf("Zařízení: %s (%s %% hovorů)", *a.Device, pct(a.DeviceShare)), append(numbersIn(*a.Device), pct(a.DeviceShare))...)
	}
	if a.Firmware != nil {
		add(fmt.Sprintf("Firmware: %s (%s %% hovorů)", *a.Firmware, pct(a.FirmwareShare)), append(numbersIn(*a.Firmware), pct(a.FirmwareShare))...)
	}
	for i, r := range a.Regions {
		add(fmt.Sprintf("Kraj: %s (%s %%)", r, pct(a.RegionShares[i])), pct(a.RegionShares[i]))
	}
	return b.String(), allowed
}

var reNumber = regexp.MustCompile(`\d+(?:[.,:]\d+)*`)

func numbersIn(s string) []string { return reNumber.FindAllString(s, -1) }

// NumbersAllowed verifies every number in text appears in the allowed set (T8).
func NumbersAllowed(text string, allowed []string) bool {
	set := map[string]bool{}
	for _, a := range allowed {
		set[a] = true
		for _, part := range regexp.MustCompile(`[.,:]`).Split(a, -1) {
			set[part] = true
		}
	}
	for _, n := range numbersIn(text) {
		if set[n] {
			continue
		}
		ok := true
		for _, part := range regexp.MustCompile(`[.,:]`).Split(n, -1) {
			if !set[part] {
				ok = false
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (p *Processor) explainIncident(ctx context.Context, label string, a *store.Affected) (string, string) {
	facts, allowed := IncidentFacts(label, a)
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["title","explanation"],
		"properties":{"title":{"type":"string","maxLength":80},"explanation":{"type":"string","maxLength":400}}}`)
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := p.LLM.Chat(ctx, llm.Request{
			Messages:    []llm.Message{{Role: "system", Content: incidentSystem}, {Role: "user", Content: facts}},
			Temperature: 0, Seed: llm.Ptr(7 + attempt), MaxTokens: 250, JSONSchema: schema, SchemaName: "Incident", Priority: llm.PostCall,
		})
		if err != nil {
			logErr("incident llm", err)
			break
		}
		var out struct{ Title, Explanation string }
		if json.Unmarshal([]byte(resp.Content), &out) == nil && out.Title != "" && out.Explanation != "" &&
			NumbersAllowed(out.Title, allowed) && NumbersAllowed(out.Explanation, allowed) {
			return out.Title, out.Explanation
		}
		warnf("incident explanation rejected (attempt %d): %s", attempt+1, resp.Content)
	}
	return TemplateIncident(label, a)
}

// TemplateIncident is the deterministic fallback text.
func TemplateIncident(label string, a *store.Affected) (string, string) {
	title := label
	var b strings.Builder
	s := int(a.FirstSeenST)
	fmt.Fprintf(&b, "Od %d:%02d volalo %d zákazníků se stejným problémem.", s/3600, (s%3600)/60, a.Count)
	if a.Device != nil {
		fmt.Fprintf(&b, " Zařízení %s má %d %% z nich", *a.Device, int(math.Round(a.DeviceShare*100)))
		if a.Firmware != nil {
			fmt.Fprintf(&b, ", firmware %s %d %%", *a.Firmware, int(math.Round(a.FirmwareShare*100)))
		}
		b.WriteString(".")
	}
	return title, b.String()
}
