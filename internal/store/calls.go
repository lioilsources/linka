package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"linka/internal/model"
)

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func rawOrNull(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// UpsertCall inserts or replaces a call row of a run.
func (s *Store) UpsertCall(ctx context.Context, run int64, c *model.Call) error {
	q, _ := json.Marshal(c.Questions)
	_, err := s.DB.Exec(ctx, `INSERT INTO calls (tenant_id, run_id, id, date, t_start, duration_s, agent_id, topic, region,
		device, firmware, tariff, resolved, resolution_type, incident, phase, kind, source, hero, customer, truth, questions,
		cluster_id, has_audio, st_end, sentiment_end)
		VALUES ($1,$2,$3,NULLIF($4,'')::date,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26)
		ON CONFLICT (tenant_id, run_id, id) DO UPDATE SET duration_s=EXCLUDED.duration_s, topic=EXCLUDED.topic,
		resolved=EXCLUDED.resolved, resolution_type=EXCLUDED.resolution_type, cluster_id=EXCLUDED.cluster_id,
		st_end=EXCLUDED.st_end, sentiment_end=EXCLUDED.sentiment_end, device=EXCLUDED.device, firmware=EXCLUDED.firmware`,
		s.Tenant, run, c.ID, c.Date, c.TStart, c.DurationS, nullStr(c.AgentID), nullStr(c.Topic), nullStr(c.Region),
		c.Device, c.Firmware, c.Tariff, c.Resolved, nullStr(c.ResolutionType), c.Incident, c.Phase, c.Kind, c.Source, c.Hero,
		rawOrNull(c.Customer), rawOrNull(c.Truth), json.RawMessage(q), c.ClusterID, c.HasAudio, c.StEnd, c.SentimentEnd)
	if err != nil {
		return fmt.Errorf("upsert call %s: %w", c.ID, err)
	}
	return nil
}

// SetCallCluster stores the cluster assignment.
func (s *Store) SetCallCluster(ctx context.Context, run int64, callID, clusterID string) error {
	_, err := s.DB.Exec(ctx, `UPDATE calls SET cluster_id = $4 WHERE tenant_id=$1 AND run_id=$2 AND id=$3`, s.Tenant, run, callID, clusterID)
	return err
}

// ReplaceSegments stores the transcript of a call.
func (s *Store) ReplaceSegments(ctx context.Context, run int64, callID string, segs []model.Segment) error {
	b := &pgx.Batch{}
	b.Queue(`DELETE FROM segments WHERE tenant_id=$1 AND run_id=$2 AND call_id=$3`, s.Tenant, run, callID)
	for _, g := range segs {
		b.Queue(`INSERT INTO segments (tenant_id, run_id, call_id, seq, speaker, t0, t1, text, masked_text, asr_ms)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, s.Tenant, run, callID, g.Seq, g.Speaker, g.T0, g.T1, g.Text, nullStr(g.MaskedText), g.ASRMS)
	}
	return s.DB.SendBatch(ctx, b).Close()
}

// UpsertSegment stores one live segment.
func (s *Store) UpsertSegment(ctx context.Context, run int64, callID string, g model.Segment) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO segments (tenant_id, run_id, call_id, seq, speaker, t0, t1, text, asr_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tenant_id, run_id, call_id, seq) DO UPDATE SET text=EXCLUDED.text`,
		s.Tenant, run, callID, g.Seq, g.Speaker, g.T0, g.T1, g.Text, g.ASRMS)
	return err
}

// SetMasked stores masked texts.
func (s *Store) SetMasked(ctx context.Context, run int64, callID string, segs []model.Segment) error {
	b := &pgx.Batch{}
	for _, g := range segs {
		b.Queue(`UPDATE segments SET masked_text=$5 WHERE tenant_id=$1 AND run_id=$2 AND call_id=$3 AND seq=$4`,
			s.Tenant, run, callID, g.Seq, g.MaskedText)
	}
	return s.DB.SendBatch(ctx, b).Close()
}

func (s *Store) Segments(ctx context.Context, run int64, callID string) ([]model.Segment, error) {
	rows, err := s.DB.Query(ctx, `SELECT seq, speaker, t0, t1, text, COALESCE(masked_text, ''), asr_ms FROM segments
		WHERE tenant_id=$1 AND run_id=$2 AND call_id=$3 ORDER BY seq`, s.Tenant, run, callID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Segment
	for rows.Next() {
		var g model.Segment
		var t0, t1 float32
		if err := rows.Scan(&g.Seq, &g.Speaker, &t0, &t1, &g.Text, &g.MaskedText, &g.ASRMS); err != nil {
			return nil, err
		}
		g.T0, g.T1 = round2(float64(t0)), round2(float64(t1))
		out = append(out, g)
	}
	return out, rows.Err()
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }

func (s *Store) UpsertAnalysis(ctx context.Context, run int64, callID string, a *model.Analysis, latencyMS, tin, tout int) error {
	body, _ := json.Marshal(a)
	_, err := s.DB.Exec(ctx, `INSERT INTO analyses (tenant_id, run_id, call_id, body, latency_ms, tokens_in, tokens_out)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (tenant_id, run_id, call_id) DO UPDATE SET body=EXCLUDED.body,
		latency_ms=EXCLUDED.latency_ms, tokens_in=EXCLUDED.tokens_in, tokens_out=EXCLUDED.tokens_out`,
		s.Tenant, run, callID, json.RawMessage(body), latencyMS, tin, tout)
	return err
}

// Analysis returns the stored analysis or nil.
func (s *Store) Analysis(ctx context.Context, run int64, callID string) (*model.Analysis, int, error) {
	var body []byte
	var lat int
	err := s.DB.QueryRow(ctx, `SELECT body, latency_ms FROM analyses WHERE tenant_id=$1 AND run_id=$2 AND call_id=$3`,
		s.Tenant, run, callID).Scan(&body, &lat)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var a model.Analysis
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, 0, err
	}
	return &a, lat, nil
}

// AnalyzedIDs returns call ids that already have an analysis in run.
func (s *Store) AnalyzedIDs(ctx context.Context, run int64) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT call_id FROM analyses WHERE tenant_id=$1 AND run_id=$2`, s.Tenant, run)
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

// ReplaceCallChunks stores the indexed chunks of a call.
func (s *Store) ReplaceCallChunks(ctx context.Context, run int64, callID string, st float64, chunks []model.Chunk) error {
	b := &pgx.Batch{}
	b.Queue(`DELETE FROM call_chunks WHERE tenant_id=$1 AND run_id=$2 AND call_id=$3`, s.Tenant, run, callID)
	for _, c := range chunks {
		b.Queue(`INSERT INTO call_chunks (tenant_id, run_id, call_id, kind, seq_from, seq_to, text, st, embedding)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, s.Tenant, run, callID, c.Kind, c.SeqFrom, c.SeqTo, c.Text, st, vec(c.Embedding))
	}
	return s.DB.SendBatch(ctx, b).Close()
}

// UpsertSolution stores a hint source.
func (s *Store) UpsertSolution(ctx context.Context, run int64, so *model.Solution) error {
	steps, _ := json.Marshal(so.Steps)
	if so.Symptoms == nil {
		so.Symptoms = []string{}
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO solutions (tenant_id, run_id, id, source_type, source_id, title, issue_signature,
		symptoms, steps, agent_name, resolved_at, resolved_st, handle_time_s, cluster_id, cluster_key, verified, public, embedding)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now(),$11,$12,$13,$14,$15,$16,$17)
		ON CONFLICT (tenant_id, run_id, id) DO UPDATE SET title=EXCLUDED.title, issue_signature=EXCLUDED.issue_signature,
		symptoms=EXCLUDED.symptoms, steps=EXCLUDED.steps, verified=EXCLUDED.verified, public=EXCLUDED.public,
		cluster_id=EXCLUDED.cluster_id, embedding=EXCLUDED.embedding, resolved_st=EXCLUDED.resolved_st`,
		s.Tenant, run, so.ID, so.SourceType, so.SourceID, so.Title, so.IssueSignature, so.Symptoms, json.RawMessage(steps),
		so.AgentName, so.ResolvedST, so.HandleTimeS, so.ClusterID, so.ClusterKey, so.Verified, so.Public, vec(so.Embedding))
	if err != nil {
		return fmt.Errorf("upsert solution %s: %w", so.ID, err)
	}
	return nil
}

// SetSolutionCluster links a call solution to its cluster.
func (s *Store) SetSolutionCluster(ctx context.Context, run int64, id, clusterID string) error {
	_, err := s.DB.Exec(ctx, `UPDATE solutions SET cluster_id=$4 WHERE tenant_id=$1 AND run_id=$2 AND id=$3`, s.Tenant, run, id, clusterID)
	return err
}

// SearchSolutions returns the k nearest solutions in run 0 and run (exact search).
func (s *Store) SearchSolutions(ctx context.Context, run int64, q []float32, k int) ([]model.Solution, error) {
	rows, err := s.DB.Query(ctx, `SELECT run_id, id, source_type, source_id, title, issue_signature, symptoms, steps,
		agent_name, resolved_st, handle_time_s, cluster_id, cluster_key, verified, public, 1 - (embedding <=> $3) AS cos
		FROM solutions WHERE tenant_id=$1 AND run_id IN (0, $2)
		ORDER BY embedding <=> $3 LIMIT $4`, s.Tenant, run, vec(q), k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Solution
	for rows.Next() {
		var so model.Solution
		var steps []byte
		var rst float32
		if err := rows.Scan(&so.Run, &so.ID, &so.SourceType, &so.SourceID, &so.Title, &so.IssueSignature, &so.Symptoms, &steps,
			&so.AgentName, &rst, &so.HandleTimeS, &so.ClusterID, &so.ClusterKey, &so.Verified, &so.Public, &so.Cos); err != nil {
			return nil, err
		}
		so.ResolvedST = float64(rst)
		_ = json.Unmarshal(steps, &so.Steps)
		out = append(out, so)
	}
	return out, rows.Err()
}

// SearchCallChunks searches indexed calls of run 0 and run.
func (s *Store) SearchCallChunks(ctx context.Context, run int64, q []float32, k int) ([]model.Hit, error) {
	rows, err := s.DB.Query(ctx, `SELECT cc.call_id, cc.kind, COALESCE(cc.seq_from, 0), cc.text, cc.st, 1 - (cc.embedding <=> $3) AS cos,
		COALESCE(a.body->>'issue_signature', '')
		FROM call_chunks cc LEFT JOIN analyses a ON a.tenant_id=cc.tenant_id AND a.run_id=cc.run_id AND a.call_id=cc.call_id
		WHERE cc.tenant_id=$1 AND cc.run_id IN (0, $2)
		ORDER BY cc.embedding <=> $3 LIMIT $4`, s.Tenant, run, vec(q), k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Hit
	for rows.Next() {
		var h model.Hit
		var kind string
		var st float32
		if err := rows.Scan(&h.CallID, &kind, &h.SeqFrom, &h.Text, &st, &h.Cos, &h.Title); err != nil {
			return nil, err
		}
		h.ST = float64(st)
		h.Kind = "call"
		h.Ref = "H-" + h.CallID
		out = append(out, h)
	}
	return out, rows.Err()
}

// SearchKB searches KB chunks (and approved runbook chunks) of run 0 and run.
func (s *Store) SearchKB(ctx context.Context, run int64, q []float32, k int, publicOnly bool) ([]model.Hit, error) {
	rows, err := s.DB.Query(ctx, `SELECT doc_id, title, text, st, 1 - (embedding <=> $3) AS cos FROM kb_chunks
		WHERE tenant_id=$1 AND run_id IN (0, $2) AND ($4 = false OR audience = 'public')
		ORDER BY embedding <=> $3 LIMIT $5`, s.Tenant, run, vec(q), publicOnly, k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Hit
	for rows.Next() {
		var h model.Hit
		var st float32
		if err := rows.Scan(&h.Ref, &h.Title, &h.Text, &st, &h.Cos); err != nil {
			return nil, err
		}
		h.ST = float64(st)
		h.Kind = "kb"
		h.Verified = true
		if len(h.Ref) > 3 && h.Ref[:3] == "RB-" {
			h.Kind = "runbook"
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// --- KB ---

type KBDoc struct {
	ID, Title, Topic, Audience string
	ClusterKeys, Steps         []string
	Body                       string
}

func (s *Store) UpsertKBDoc(ctx context.Context, run int64, d KBDoc) error {
	steps, _ := json.Marshal(d.Steps)
	if d.ClusterKeys == nil {
		d.ClusterKeys = []string{}
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO kb_docs (tenant_id, run_id, id, title, topic, audience, cluster_keys, steps, body)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tenant_id, run_id, id) DO UPDATE SET title=EXCLUDED.title,
		topic=EXCLUDED.topic, audience=EXCLUDED.audience, cluster_keys=EXCLUDED.cluster_keys, steps=EXCLUDED.steps, body=EXCLUDED.body`,
		s.Tenant, run, d.ID, d.Title, d.Topic, d.Audience, d.ClusterKeys, json.RawMessage(steps), d.Body)
	return err
}

// ReplaceKBChunks stores chunks of a KB doc or a published runbook.
func (s *Store) ReplaceKBChunks(ctx context.Context, run int64, docID, audience, title string, st float64, chunks []model.Chunk) error {
	b := &pgx.Batch{}
	b.Queue(`DELETE FROM kb_chunks WHERE tenant_id=$1 AND run_id=$2 AND doc_id=$3`, s.Tenant, run, docID)
	for _, c := range chunks {
		b.Queue(`INSERT INTO kb_chunks (tenant_id, run_id, doc_id, audience, title, text, st, embedding) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			s.Tenant, run, docID, audience, title, c.Text, st, vec(c.Embedding))
	}
	return s.DB.SendBatch(ctx, b).Close()
}

func (s *Store) KBDocIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT DISTINCT doc_id FROM kb_chunks WHERE tenant_id=$1 AND run_id=0`, s.Tenant)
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
