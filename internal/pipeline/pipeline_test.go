package pipeline

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"linka/internal/dataset"
	"linka/internal/model"
	"linka/internal/store"
)

func TestSchemaCopyMatchesContract(t *testing.T) {
	want, err := os.ReadFile("../../contracts/analysis.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(analysisSchemaRaw)) {
		t.Fatal("internal/pipeline/analysis.schema.json differs from contracts/analysis.schema.json")
	}
	var m map[string]any
	if err := json.Unmarshal(AnalysisSchema(), &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["$schema"]; ok {
		t.Fatal("$schema must be stripped for response_format")
	}
}

func TestMaskHeroPII(t *testing.T) {
	dev := "WX-300"
	cust := &dataset.Customer{Name: "Tomáš Vrba", CustomerNo: "81234567", Phone: "+420 199 012 412",
		BirthDate: "1984-03-02", Address: "Zahradní 14, Praha", Device: &dev}
	m := NewMasker(cust, []model.PII{{Seq: 2, Type: "name", Text: "Tomáš Vrba"}})
	cases := map[string]string{
		"Dobrý den, tady Tomáš Vrba.":                "Dobrý den, tady [JMÉNO].",
		"Děkuji, pane Vrbo, a panu Vrbovi to pošlu.": "Děkuji, pane [JMÉNO], a panu [JMÉNO] to pošlu.",
		"Zákaznické číslo je 81234567.":              "Zákaznické číslo je [ZÁK. ČÍSLO].",
		"Číslo 8123 4567 prosím.":                    "Číslo [ZÁK. ČÍSLO] prosím.",
		"Osm jedna dva tři čtyři pět šest sedm.":     "[ZÁK. ČÍSLO].",
		"Volejte na +420 199 012 412.":               "Volejte na [TELEFON].",
		"Narozen 2. 3. 1984.":                        "Narozen [DATUM NAR.].",
		"Bydlím Zahradní 14, Praha.":                 "Bydlím [ADRESA].",
		"Pište na tomas.vrba@example.cz.":            "Pište na [E-MAIL].",
		"Modem WX-300 má firmware 3.2.1.":            "Modem WX-300 má firmware 3.2.1.",
		"Vrbový proutek":                             "[JMÉNO] proutek",
	}
	for in, want := range cases {
		if got := m.Text(in); got != want {
			t.Errorf("mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseAnalysisNormalizes(t *testing.T) {
	segs := []model.Segment{{Seq: 1}, {Seq: 2}, {Seq: 3}}
	raw := `noise {"summary":"S","topic":"nope","issue_signature":"X","symptoms":["a","b","c","d"],"products":[],"device":null,
	"firmware":null,"resolved":true,"resolution_type":"weird","resolution_steps":["k"],"root_cause":null,
	"sentiment":{"start":-5,"end":3,"turning_point_seq":99},"qa":[{"item":"closing","pass":true,"evidence_seq":3},
	{"item":"greeting","pass":true,"evidence_seq":42}],"next_action":"","crm_note":"","followup_sms":null,"pii":[]}`
	a, err := ParseAnalysis(raw, []string{"internet_porucha", "ostatni"}, segs)
	if err != nil {
		t.Fatal(err)
	}
	if a.Topic != "ostatni" || a.ResolutionType != "fixed_on_call" || len(a.Symptoms) != 3 {
		t.Fatalf("not normalized: %+v", a)
	}
	if a.Sentiment.Start != -2 || a.Sentiment.End != 2 || a.Sentiment.TurningPointSeq != nil {
		t.Fatalf("sentiment: %+v", a.Sentiment)
	}
	if len(a.QA) != 6 || a.QA[0].Item != "greeting" || a.QA[0].EvidenceSeq != nil || a.QA[5].Item != "closing" || *a.QA[5].EvidenceSeq != 3 {
		t.Fatalf("qa: %+v", a.QA)
	}
	if _, err := ParseAnalysis(`{"summary":""}`, nil, segs); err == nil {
		t.Fatal("expected error for empty summary")
	}
}

func TestBuildChunksWindows(t *testing.T) {
	var segs []model.Segment
	for i := 1; i <= 12; i++ {
		segs = append(segs, model.Segment{Seq: i, Speaker: "agent", MaskedText: "t"})
	}
	ch := BuildChunks(segs, &model.Analysis{Summary: "s", IssueSignature: "i"})
	// summary + windows 1-6, 6-11, 11-12
	if len(ch) != 4 || ch[1].SeqFrom != 1 || ch[1].SeqTo != 6 || ch[2].SeqFrom != 6 || ch[3].SeqFrom != 11 || ch[3].SeqTo != 12 {
		t.Fatalf("chunks: %+v", ch)
	}
}

func TestIncidentNumbersVerified(t *testing.T) {
	dev, fw := "WX-300", "3.2.1"
	a := &store.Affected{Count: 23, Device: &dev, DeviceShare: 1, Firmware: &fw, FirmwareShare: 0.96,
		Regions: []string{"praha"}, RegionShares: []float64{0.4}, FirstSeenST: 50580, Resolved: 9}
	_, allowed := IncidentFacts("WX-300 bez internetu", a)
	if !NumbersAllowed("Od 14:03 volalo 23 zákazníků s modemem WX-300 a firmwarem 3.2.1 (96 %).", allowed) {
		t.Fatal("valid numbers rejected")
	}
	if NumbersAllowed("Volalo 25 zákazníků.", allowed) {
		t.Fatal("invented number accepted")
	}
	title, expl := TemplateIncident("WX-300 bez internetu", a)
	if !NumbersAllowed(title+" "+expl, allowed) {
		t.Fatalf("template uses numbers outside facts: %s", expl)
	}
}

func TestSegmentsFromTurns(t *testing.T) {
	segs := SegmentsFromTurns([]dataset.Turn{{Speaker: "agent", Text: "Dobrý den"}, {Speaker: "customer", Text: strings.Repeat("slovo ", 26)}}, nil)
	if segs[0].Seq != 1 || segs[1].T0 <= segs[0].T1 || segs[1].T1-segs[1].T0 < 9 {
		t.Fatalf("%+v", segs)
	}
}

func TestPercentile(t *testing.T) {
	if Percentile([]int{5, 1, 3, 2, 4}, 0.5) != 3 || Percentile(nil, 0.5) != 0 || Percentile([]int{1, 2, 3, 4, 100}, 0.95) != 100 {
		t.Fatal("percentile")
	}
}
