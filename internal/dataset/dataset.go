// Package dataset reads the callcenter-synth output (contracts/dataset.md).
package dataset

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Customer struct {
	Name       string  `json:"name"`
	CustomerNo string  `json:"customer_no"`
	Region     string  `json:"region"`
	Device     *string `json:"device"`
	Firmware   *string `json:"firmware"`
	Tariff     *string `json:"tariff"`
	Phone      string  `json:"phone,omitempty"`
	BirthDate  string  `json:"birth_date,omitempty"`
	Address    string  `json:"address,omitempty"`
}

// Public strips fields that never go to the UI events (call.started customer card).
func (c Customer) Public() map[string]any {
	return map[string]any{
		"name": c.Name, "customer_no": c.CustomerNo, "region": c.Region,
		"device": c.Device, "firmware": c.Firmware, "tariff": c.Tariff,
	}
}

type Truth struct {
	IssueSignature string   `json:"issue_signature"`
	Steps          []string `json:"steps"`
	ClusterKey     string   `json:"cluster_key"`
}

type Turn struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
	Say     string `json:"say,omitempty"`
}

type Sentiment struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Call is the common row shape of seed/ and day/ calls.
type Call struct {
	ID             string    `json:"id"`
	Date           string    `json:"date"`
	TStart         int       `json:"t_start"`
	DurationS      float64   `json:"duration_s"`
	AgentID        string    `json:"agent_id"`
	Customer       Customer  `json:"customer"`
	Topic          string    `json:"topic"`
	Incident       *string   `json:"incident"`
	Phase          *string   `json:"phase"`
	Resolved       bool      `json:"resolved"`
	ResolutionType string    `json:"resolution_type"`
	Sentiment      Sentiment `json:"sentiment"`
	Truth          Truth     `json:"truth"`
	Turns          []Turn    `json:"turns"`
	Audio          *string   `json:"audio"`
	Hero           *string   `json:"hero"`
	Questions      []string  `json:"questions"`
}

func (c *Call) StEnd() float64 { return float64(c.TStart) + c.DurationS }

// HistoryCall is a metadata-only row of history/calls.jsonl.gz.
type HistoryCall struct {
	ID        string  `json:"id"`
	Date      string  `json:"date"`
	TStart    int     `json:"t_start"`
	DurationS float64 `json:"duration_s"`
	AgentID   string  `json:"agent_id"`
	Topic     string  `json:"topic"`
	Region    string  `json:"region"`
	Device    *string `json:"device"`
	Resolved  bool    `json:"resolved"`
	Incident  *string `json:"incident"`
}

type Agent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Short   string `json:"short"`
	Team    string `json:"team"`
	VoiceID string `json:"voice_id"`
}

type Issue struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type Topic struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	Share      float64 `json:"share"`
	AHTMedianS float64 `json:"aht_median_s"`
	Issues     []Issue `json:"issues"`
}

type Taxonomy struct {
	Topics    []Topic          `json:"topics"`
	QAItems   []map[string]any `json:"qa_items"`
	Regions   []map[string]any `json:"regions"`
	Devices   []map[string]any `json:"devices"`
	Tariffs   []map[string]any `json:"tariffs"`
	Incidents []struct {
		Key   string `json:"key"`
		Topic string `json:"topic"`
		Label string `json:"label"`
	} `json:"incidents"`
	Raw json.RawMessage `json:"-"`
}

// IssueLabel finds the human label of an issue/cluster key.
func (t *Taxonomy) IssueLabel(key string) string {
	for _, tp := range t.Topics {
		for _, is := range tp.Issues {
			if is.Key == key {
				return is.Label
			}
		}
	}
	for _, in := range t.Incidents {
		if in.Key == key {
			return in.Label
		}
	}
	return key
}

func (t *Taxonomy) TopicIDs() []string {
	ids := make([]string, len(t.Topics))
	for i, tp := range t.Topics {
		ids[i] = tp.ID
	}
	return ids
}

type KBDoc struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Topic       string   `yaml:"topic"`
	Audience    string   `yaml:"audience"`
	ClusterKeys []string `yaml:"cluster_keys"`
	Steps       []string `yaml:"steps"`
	Body        string   `yaml:"-"`
}

type Beat struct {
	ID     string  `yaml:"id" json:"id"`
	Title  string  `yaml:"title" json:"title"`
	Kind   string  `yaml:"kind" json:"kind"`
	StFrom float64 `yaml:"st_from" json:"st_from"`
	StTo   float64 `yaml:"st_to" json:"st_to"`
	WallS  float64 `yaml:"wall_s" json:"wall_s"`
	Call   string  `yaml:"call" json:"call"`
	Note   string  `yaml:"note" json:"note"`
}

// HeroRef is an entry of the optional scenario `heroes` map (contract 1.1).
type HeroRef struct {
	Call   string  `yaml:"call" json:"call"`
	StFrom float64 `yaml:"st_from" json:"st_from"`
	StTo   float64 `yaml:"st_to" json:"st_to"`
}

// Scenario is scenario.yaml; unknown keys are ignored (forward compatible).
type Scenario struct {
	Day    string             `yaml:"day"`
	Beats  []Beat             `yaml:"beats"`
	Heroes map[string]HeroRef `yaml:"heroes"`
}

type Manifest struct {
	Contract    int            `json:"contract"`
	Version     string         `json:"version"`
	Brand       string         `json:"brand"`
	Day         string         `json:"day"`
	Counts      map[string]int `json:"counts"`
	Attribution []string       `json:"attribution"`
}

type EvalHint struct {
	ID                 string  `json:"id"`
	Call               string  `json:"call"`
	Query              string  `json:"query"`
	ExpectedClusterKey *string `json:"expected_cluster_key"`
}

// TurnTimes is one row of day/audio/<id>.turns.json.
type TurnTimes struct {
	Seq     int     `json:"seq"`
	Speaker string  `json:"speaker"`
	T0      float64 `json:"t0"`
	T1      float64 `json:"t1"`
	Text    string  `json:"text"`
}

// Dataset is a loaded dataset directory.
type Dataset struct {
	Dir      string
	Manifest Manifest
	Taxonomy *Taxonomy
	Agents   []Agent
	KB       []KBDoc
	Day      []Call
	Scenario Scenario
}

// Load reads the small parts eagerly (history and seed are streamed separately).
func Load(dir string) (*Dataset, error) {
	d := &Dataset{Dir: dir}
	if err := readJSON(filepath.Join(dir, "manifest.json"), &d.Manifest); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "taxonomy.json"))
	if err != nil {
		return nil, fmt.Errorf("taxonomy: %w", err)
	}
	d.Taxonomy = &Taxonomy{}
	if err := json.Unmarshal(raw, d.Taxonomy); err != nil {
		return nil, fmt.Errorf("taxonomy: %w", err)
	}
	d.Taxonomy.Raw = raw
	if err := readJSON(filepath.Join(dir, "agents.json"), &d.Agents); err != nil {
		return nil, err
	}
	if d.KB, err = loadKB(filepath.Join(dir, "kb")); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "scenario.yaml")); err == nil {
		if err := yaml.Unmarshal(b, &d.Scenario); err != nil {
			return nil, fmt.Errorf("scenario.yaml: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := ReadJSONL(filepath.Join(dir, "day", "calls.jsonl"), func(c *Call) error {
		d.Day = append(d.Day, *c)
		return nil
	}); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	sort.SliceStable(d.Day, func(i, j int) bool { return d.Day[i].TStart < d.Day[j].TStart })
	return d, nil
}

func (d *Dataset) Agent(id string) Agent {
	for _, a := range d.Agents {
		if a.ID == id {
			return a
		}
	}
	return Agent{ID: id, Name: id, Short: id}
}

func (d *Dataset) DayCall(id string) *Call {
	for i := range d.Day {
		if d.Day[i].ID == id {
			return &d.Day[i]
		}
	}
	return nil
}

// AudioPath returns the absolute path of a call's audio file with the given extension.
func (d *Dataset) AudioPath(id, ext string) string {
	return filepath.Join(d.Dir, "day", "audio", id+ext)
}

// TurnTimes reads day/audio/<id>.turns.json if present.
func (d *Dataset) TurnTimes(id string) ([]TurnTimes, error) {
	var tt []TurnTimes
	err := readJSON(d.AudioPath(id, ".turns.json"), &tt)
	return tt, err
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// ReadJSONL streams a .jsonl or .jsonl.gz file.
func ReadJSONL[T any](path string, fn func(*T) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		defer gz.Close()
		r = gz
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	line := 0
	for sc.Scan() {
		line++
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(b, &v); err != nil {
			return fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if err := fn(&v); err != nil {
			return err
		}
	}
	return sc.Err()
}

// ReadEvalHints reads eval/hints.jsonl.
func (d *Dataset) ReadEvalHints() ([]EvalHint, error) {
	var out []EvalHint
	err := ReadJSONL(filepath.Join(d.Dir, "eval", "hints.jsonl"), func(e *EvalHint) error {
		out = append(out, *e)
		return nil
	})
	return out, err
}

func loadKB(dir string) ([]KBDoc, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var docs []KBDoc
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		doc, err := ParseKB(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

// ParseKB parses a markdown file with YAML frontmatter.
func ParseKB(b []byte) (KBDoc, error) {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return KBDoc{}, fmt.Errorf("missing frontmatter")
	}
	end := strings.Index(s[4:], "\n---")
	if end < 0 {
		return KBDoc{}, fmt.Errorf("unterminated frontmatter")
	}
	var doc KBDoc
	if err := yaml.Unmarshal([]byte(s[4:4+end]), &doc); err != nil {
		return KBDoc{}, fmt.Errorf("frontmatter: %w", err)
	}
	rest := s[4+end+4:]
	doc.Body = strings.TrimSpace(strings.TrimPrefix(rest, "\n"))
	if doc.Audience == "" {
		doc.Audience = "internal"
	}
	return doc, nil
}
