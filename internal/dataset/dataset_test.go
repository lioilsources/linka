package dataset

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLoadFixture(t *testing.T) {
	d, err := Load("../testdata/dataset")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Taxonomy.Topics) != 12 || len(d.Agents) == 0 || len(d.KB) != 3 || len(d.Day) == 0 || len(d.Scenario.Beats) != 9 {
		t.Fatalf("%d topics %d agents %d kb %d day %d beats", len(d.Taxonomy.Topics), len(d.Agents), len(d.KB), len(d.Day), len(d.Scenario.Beats))
	}
	if d.DayCall("c-00412").Hero == nil || d.Agent("a01").Short != "Jana K." {
		t.Fatal("hero/agent lookup")
	}
	if d.Taxonomy.IssueLabel("A") == "A" {
		t.Fatal("incident label")
	}
	n := 0
	if err := ReadJSONL(filepath.Join(d.Dir, "seed", "calls.jsonl.gz"), func(c *Call) error { n++; return nil }); err != nil || n != 8 {
		t.Fatalf("seed %d %v", n, err)
	}
}

func TestScenarioTolerant(t *testing.T) {
	src := `day: '2026-12-15'
future_key: 1
beats:
- {id: B1, title: Hovor H1, kind: realtime, call: c-00478, st_from: 50700, extra: x}
heroes:
  H1: {call: c-00478, st_from: 50700, st_to: 50878, time: '14:05'}
`
	var s Scenario
	if err := yaml.Unmarshal([]byte(src), &s); err != nil {
		t.Fatal(err)
	}
	if s.Heroes["H1"].StTo != 50878 || s.Beats[0].Call != "c-00478" {
		t.Fatalf("%+v", s)
	}
}

func TestParseKB(t *testing.T) {
	doc, err := ParseKB([]byte("---\nid: KB-01\ntitle: T\nsteps:\n  - a\n---\nBody\n"))
	if err != nil || doc.ID != "KB-01" || doc.Audience != "internal" || doc.Body != "Body" || len(doc.Steps) != 1 {
		t.Fatalf("%+v %v", doc, err)
	}
	if _, err := ParseKB([]byte("no frontmatter")); err == nil {
		t.Fatal("expected error")
	}
	_ = os.Remove
}
