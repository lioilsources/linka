// Package model holds the domain types shared by store, pipeline and api.
package model

import "encoding/json"

// Analysis mirrors contracts/analysis.schema.json.
type Analysis struct {
	Summary         string    `json:"summary"`
	Topic           string    `json:"topic"`
	IssueSignature  string    `json:"issue_signature"`
	Symptoms        []string  `json:"symptoms"`
	Products        []string  `json:"products"`
	Device          *string   `json:"device"`
	Firmware        *string   `json:"firmware"`
	Resolved        bool      `json:"resolved"`
	ResolutionType  string    `json:"resolution_type"`
	ResolutionSteps []string  `json:"resolution_steps"`
	RootCause       *string   `json:"root_cause"`
	Sentiment       Sentiment `json:"sentiment"`
	QA              []QAItem  `json:"qa"`
	NextAction      string    `json:"next_action"`
	CRMNote         string    `json:"crm_note"`
	FollowupSMS     *string   `json:"followup_sms"`
	PII             []PII     `json:"pii"`
}

type Sentiment struct {
	Start           int  `json:"start"`
	End             int  `json:"end"`
	TurningPointSeq *int `json:"turning_point_seq"`
}

type QAItem struct {
	Item        string `json:"item"`
	Pass        bool   `json:"pass"`
	EvidenceSeq *int   `json:"evidence_seq"`
}

type PII struct {
	Seq  int    `json:"seq"`
	Type string `json:"type"`
	Text string `json:"text"`
}

// Segment is one transcript turn.
type Segment struct {
	Seq        int     `json:"seq"`
	Speaker    string  `json:"speaker"`
	T0         float64 `json:"t0"`
	T1         float64 `json:"t1"`
	Text       string  `json:"text"`
	MaskedText string  `json:"masked_text,omitempty"`
	ASRMS      int     `json:"asr_ms,omitempty"`
}

// Call is a call row as stored for a run.
type Call struct {
	ID             string          `json:"id"`
	Date           string          `json:"date"`
	TStart         int             `json:"t_start"`
	DurationS      float64         `json:"duration_s"`
	AgentID        string          `json:"agent_id"`
	Topic          string          `json:"topic"`
	Region         string          `json:"region"`
	Device         *string         `json:"device"`
	Firmware       *string         `json:"firmware"`
	Tariff         *string         `json:"tariff"`
	Resolved       bool            `json:"resolved"`
	ResolutionType string          `json:"resolution_type"`
	Incident       *string         `json:"incident"`
	Phase          *string         `json:"phase"`
	Kind           string          `json:"kind"`   // seed | day | live
	Source         string          `json:"source"` // live | batch
	Hero           *string         `json:"hero"`
	Customer       json.RawMessage `json:"customer"`
	Truth          json.RawMessage `json:"truth"`
	Questions      []string        `json:"questions"`
	ClusterID      *string         `json:"cluster_id"`
	HasAudio       bool            `json:"has_audio"`
	StEnd          float64         `json:"st_end"`
	SentimentEnd   *int            `json:"sentiment_end"`
}

// Chunk is a text to be indexed with its embedding.
type Chunk struct {
	Kind      string    `json:"kind"`
	SeqFrom   int       `json:"seq_from"`
	SeqTo     int       `json:"seq_to"`
	Text      string    `json:"text"`
	Embedding []float32 `json:"-"`
}

// Solution is a row of solutions (hint source).
type Solution struct {
	ID             string    `json:"id"`
	SourceType     string    `json:"source_type"`
	SourceID       string    `json:"source_id"`
	Title          string    `json:"title"`
	IssueSignature string    `json:"issue_signature"`
	Symptoms       []string  `json:"symptoms"`
	Steps          []string  `json:"steps"`
	AgentName      *string   `json:"agent_name"`
	ResolvedST     float64   `json:"resolved_st"`
	HandleTimeS    *int      `json:"handle_time_s"`
	ClusterID      *string   `json:"cluster_id"`
	ClusterKey     *string   `json:"cluster_key"`
	Verified       bool      `json:"verified"`
	Public         bool      `json:"public"`
	Embedding      []float32 `json:"-"`
	// Cos is filled by searches.
	Cos float64 `json:"-"`
	Run int64   `json:"-"`
}

// SolutionText is the embedding text of a solution (plan §5.6).
func SolutionText(signature string, symptoms []string) string {
	s := signature
	if len(symptoms) > 0 {
		s += "\n"
		for i, x := range symptoms {
			if i > 0 {
				s += "; "
			}
			s += x
		}
	}
	return s
}

// Hit is a retrieval result for RAG.
type Hit struct {
	Ref      string  `json:"ref"`  // H-c-00412 | RB-1 | KB-07
	Kind     string  `json:"kind"` // call | runbook | kb
	CallID   string  `json:"call,omitempty"`
	Title    string  `json:"title"`
	Text     string  `json:"text"`
	Verified bool    `json:"verified"`
	ST       float64 `json:"st"`
	Cos      float64 `json:"cos"`
	SeqFrom  int     `json:"seq_from,omitempty"`
}

// Runbook is the body of runbook.drafted.
type Runbook struct {
	RunbookID       string        `json:"runbook_id"`
	Version         int           `json:"version"`
	ClusterID       string        `json:"cluster_id"`
	Title           string        `json:"title"`
	AppliesWhen     []string      `json:"applies_when"`
	Steps           []RunbookStep `json:"steps"`
	Verify          string        `json:"verify"`
	EscalateWhen    string        `json:"escalate_when"`
	CustomerMessage string        `json:"customer_message"`
	ApprovedBy      *string       `json:"approved_by,omitempty"`
}

type RunbookStep struct {
	Text    string   `json:"text"`
	Sources []string `json:"sources"`
}

// Ptr returns a pointer to v.
func Ptr[T any](v T) *T { return &v }

// Str dereferences a string pointer.
func Str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
