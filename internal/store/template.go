package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"linka/internal/model"
)

// TemplateCall is a precomputed background call of day D (plan §7.0 step 4).
type TemplateCall struct {
	CallID       string
	StEnd        float64
	Call         json.RawMessage // dataset.Call JSON
	Analysis     model.Analysis
	LatencyMS    int
	TokensIn     int
	TokensOut    int
	Segments     []model.Segment
	SigEmbedding []float32
	SolEmbedding []float32 // nil when no solution
	Chunks       []model.Chunk
}

func (s *Store) UpsertTemplate(ctx context.Context, t *TemplateCall) error {
	ab, _ := json.Marshal(t.Analysis)
	sb, _ := json.Marshal(t.Segments)
	var sol any
	if t.SolEmbedding != nil {
		sol = vec(t.SolEmbedding)
	}
	b := &pgx.Batch{}
	b.Queue(`INSERT INTO day_template (tenant_id, call_id, st_end, call, analysis, latency_ms, tokens_in, tokens_out, segments, sig_embedding, sol_embedding)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (tenant_id, call_id) DO UPDATE SET st_end=EXCLUDED.st_end,
		call=EXCLUDED.call, analysis=EXCLUDED.analysis, latency_ms=EXCLUDED.latency_ms, tokens_in=EXCLUDED.tokens_in,
		tokens_out=EXCLUDED.tokens_out, segments=EXCLUDED.segments, sig_embedding=EXCLUDED.sig_embedding, sol_embedding=EXCLUDED.sol_embedding`,
		s.Tenant, t.CallID, t.StEnd, t.Call, json.RawMessage(ab), t.LatencyMS, t.TokensIn, t.TokensOut, json.RawMessage(sb),
		vec(t.SigEmbedding), sol)
	b.Queue(`DELETE FROM day_template_chunks WHERE tenant_id=$1 AND call_id=$2`, s.Tenant, t.CallID)
	for _, c := range t.Chunks {
		b.Queue(`INSERT INTO day_template_chunks (tenant_id, call_id, kind, seq_from, seq_to, text, embedding) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			s.Tenant, t.CallID, c.Kind, c.SeqFrom, c.SeqTo, c.Text, vec(c.Embedding))
	}
	if err := s.DB.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("upsert template %s: %w", t.CallID, err)
	}
	return nil
}

func (s *Store) TemplateIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT call_id FROM day_template WHERE tenant_id=$1`, s.Tenant)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m, err
}

// Templates loads the whole day template sorted by st_end (a few hundred rows).
func (s *Store) Templates(ctx context.Context) ([]*TemplateCall, error) {
	rows, err := s.DB.Query(ctx, `SELECT call_id, st_end, call, analysis, latency_ms, tokens_in, tokens_out, segments, sig_embedding, sol_embedding
		FROM day_template WHERE tenant_id=$1 ORDER BY st_end`, s.Tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*TemplateCall
	byID := map[string]*TemplateCall{}
	for rows.Next() {
		t := &TemplateCall{}
		var ab, sb []byte
		var st float32
		var sig pgvector.Vector
		var sol *pgvector.Vector
		if err := rows.Scan(&t.CallID, &st, &t.Call, &ab, &t.LatencyMS, &t.TokensIn, &t.TokensOut, &sb, &sig, &sol); err != nil {
			return nil, err
		}
		t.StEnd = float64(st)
		_ = json.Unmarshal(ab, &t.Analysis)
		_ = json.Unmarshal(sb, &t.Segments)
		t.SigEmbedding = sig.Slice()
		if sol != nil {
			t.SolEmbedding = sol.Slice()
		}
		out = append(out, t)
		byID[t.CallID] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	crows, err := s.DB.Query(ctx, `SELECT call_id, kind, COALESCE(seq_from,0), COALESCE(seq_to,0), text, embedding
		FROM day_template_chunks WHERE tenant_id=$1`, s.Tenant)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var id string
		var c model.Chunk
		var v pgvector.Vector
		if err := crows.Scan(&id, &c.Kind, &c.SeqFrom, &c.SeqTo, &c.Text, &v); err != nil {
			return nil, err
		}
		c.Embedding = v.Slice()
		if t := byID[id]; t != nil {
			t.Chunks = append(t.Chunks, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StEnd < out[j].StEnd })
	return out, crows.Err()
}

// --- read side for the API ---

// CallInfo is a call row joined for the API.
type CallInfo struct {
	model.Call
	Analysis          *model.Analysis
	AnalysisLatencyMS int
	SolutionID        *string
	Run               int64
}

// GetCall finds a call in the current run first, then run 0.
func (s *Store) GetCall(ctx context.Context, run int64, id string) (*CallInfo, error) {
	row := s.DB.QueryRow(ctx, `SELECT run_id, id, COALESCE(date::text, ''), t_start, duration_s, COALESCE(agent_id,''), COALESCE(topic,''),
		COALESCE(region,''), device, firmware, tariff, COALESCE(resolved,false), COALESCE(resolution_type,''), incident, phase, kind, source,
		hero, customer, truth, questions, cluster_id, has_audio, COALESCE(st_end, 0), sentiment_end
		FROM calls WHERE tenant_id=$1 AND run_id IN (0, $2) AND id=$3 ORDER BY run_id DESC LIMIT 1`, s.Tenant, run, id)
	ci := &CallInfo{}
	c := &ci.Call
	var dur, st float32
	var q []byte
	if err := row.Scan(&ci.Run, &c.ID, &c.Date, &c.TStart, &dur, &c.AgentID, &c.Topic, &c.Region, &c.Device, &c.Firmware, &c.Tariff,
		&c.Resolved, &c.ResolutionType, &c.Incident, &c.Phase, &c.Kind, &c.Source, &c.Hero, &c.Customer, &c.Truth, &q,
		&c.ClusterID, &c.HasAudio, &st, &c.SentimentEnd); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	c.DurationS, c.StEnd = round2(float64(dur)), float64(st)
	_ = json.Unmarshal(q, &c.Questions)
	a, lat, err := s.Analysis(ctx, ci.Run, id)
	if err != nil {
		return nil, err
	}
	ci.Analysis, ci.AnalysisLatencyMS = a, lat
	var sol string
	if err := s.DB.QueryRow(ctx, `SELECT id FROM solutions WHERE tenant_id=$1 AND run_id=$2 AND source_type='call' AND source_id=$3`,
		s.Tenant, ci.Run, id).Scan(&sol); err == nil {
		ci.SolutionID = &sol
	}
	return ci, nil
}

// CallRow is the list item of GET /api/calls (contracts/api.md).
type CallRow struct {
	ID         string  `json:"id"`
	TStart     int     `json:"t_start"`
	DurationS  float64 `json:"duration_s"`
	Topic      string  `json:"topic"`
	Resolved   bool    `json:"resolved"`
	AgentShort string  `json:"agent_short"`
	ClusterID  *string `json:"cluster_id"`
	Source     string  `json:"source"`
	HasAudio   bool    `json:"has_audio"`
}

func (s *Store) ListCalls(ctx context.Context, run int64, cluster, topic string, limit int) ([]CallRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.Query(ctx, `SELECT c.id, c.t_start, c.duration_s, COALESCE(c.topic,''), COALESCE(c.resolved,false),
		COALESCE(a.short, c.agent_id, ''), c.cluster_id, c.source, c.has_audio
		FROM calls c LEFT JOIN agents a ON a.tenant_id=c.tenant_id AND a.id=c.agent_id
		WHERE c.tenant_id=$1 AND c.run_id=$2 AND ($3='' OR c.cluster_id=$3) AND ($4='' OR c.topic=$4)
		ORDER BY c.st_end DESC NULLS LAST LIMIT $5`, s.Tenant, run, cluster, topic, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CallRow{}
	for rows.Next() {
		var r CallRow
		var dur float32
		if err := rows.Scan(&r.ID, &r.TStart, &dur, &r.Topic, &r.Resolved, &r.AgentShort, &r.ClusterID, &r.Source, &r.HasAudio); err != nil {
			return nil, err
		}
		r.DurationS = round2(float64(dur))
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertQALog stores a question/answer for auditing and the bench.
func (s *Store) InsertQALog(ctx context.Context, run int64, kind, callID, question, answer string, citations any, ms, ttft, tout int) error {
	cb, _ := json.Marshal(citations)
	_, err := s.DB.Exec(ctx, `INSERT INTO qa_log (tenant_id, run_id, kind, call_id, question, answer, citations, ms, ttft_ms, tokens_out)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, s.Tenant, run, kind, nullStr(callID), question, answer, json.RawMessage(cb), ms, ttft, tout)
	return err
}
