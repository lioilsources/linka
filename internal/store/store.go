// Package store holds all SQL. Every query is scoped by tenant; scenario queries by run.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"linka/internal/events"
)

type Store struct {
	DB     *pgxpool.Pool
	Tenant string
}

func New(db *pgxpool.Pool, tenant string) *Store { return &Store{DB: db, Tenant: tenant} }

func vec(v []float32) pgvector.Vector { return pgvector.NewVector(v) }

// EnsureTenant creates the tenant row.
func (s *Store) EnsureTenant(ctx context.Context, name string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO tenants (id, name) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, s.Tenant, name)
	if err != nil {
		return fmt.Errorf("ensure tenant: %w", err)
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO runs (tenant_id, id) VALUES ($1, 0) ON CONFLICT DO NOTHING`, s.Tenant)
	return err
}

// CurrentRun returns the latest non-deleted run > 0, or 0.
func (s *Store) CurrentRun(ctx context.Context) (int64, error) {
	var id int64
	err := s.DB.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM runs WHERE tenant_id = $1 AND NOT deleted`, s.Tenant).Scan(&id)
	return id, err
}

// NewRun allocates the next run id and copies the known clusters of run 0 into it.
func (s *Store) NewRun(ctx context.Context) (int64, error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO runs (tenant_id, id)
		SELECT $1, COALESCE(max(id), 0) + 1 FROM runs WHERE tenant_id = $1 RETURNING id`, s.Tenant).Scan(&id); err != nil {
		return 0, fmt.Errorf("new run: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clusters (tenant_id, run_id, id, label, status, cluster_key, centroid, n_centroid, count, resolved_count, created_st)
		SELECT tenant_id, $2, id, label, status, cluster_key, centroid, n_centroid, 0, 0, created_st
		FROM clusters WHERE tenant_id = $1 AND run_id = 0`, s.Tenant, id); err != nil {
		return 0, fmt.Errorf("copy clusters: %w", err)
	}
	return id, tx.Commit(ctx)
}

// DeleteRun removes all scenario rows of a run (events stay as the audit log).
func (s *Store) DeleteRun(ctx context.Context, run int64) error {
	if run == 0 {
		return errors.New("refusing to delete run 0")
	}
	for _, t := range []string{"segments", "analyses", "call_chunks", "solutions", "clusters", "runbooks", "kb_docs", "kb_chunks", "calls", "qa_log"} {
		if _, err := s.DB.Exec(ctx, `DELETE FROM `+t+` WHERE tenant_id = $1 AND run_id = $2`, s.Tenant, run); err != nil {
			return fmt.Errorf("delete run %d %s: %w", run, t, err)
		}
	}
	_, err := s.DB.Exec(ctx, `UPDATE runs SET deleted = true WHERE tenant_id = $1 AND id = $2`, s.Tenant, run)
	return err
}

// OldRuns lists runs that are not current and not yet deleted.
func (s *Store) OldRuns(ctx context.Context, current int64) ([]int64, error) {
	rows, err := s.DB.Query(ctx, `SELECT id FROM runs WHERE tenant_id = $1 AND id > 0 AND id <> $2 AND NOT deleted`, s.Tenant, current)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// --- events ---

func (s *Store) MaxEventID(ctx context.Context) (int64, error) {
	var id int64
	err := s.DB.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM events`).Scan(&id)
	return id, err
}

func (s *Store) InsertEvents(ctx context.Context, tenant string, evs []events.Event) error {
	rows := make([][]any, len(evs))
	for i, e := range evs {
		ts, _ := time.Parse("2006-01-02T15:04:05.000Z", e.TS)
		var call any
		if e.Call != "" {
			call = e.Call
		}
		rows[i] = []any{e.ID, tenant, e.Run, ts, e.ST, e.Beat, e.Type, call, []byte(e.Data)}
	}
	_, err := s.DB.CopyFrom(ctx, pgx.Identifier{"events"},
		[]string{"id", "tenant_id", "run_id", "ts", "st", "beat", "type", "call_id", "data"}, pgx.CopyFromRows(rows))
	return err
}

func (s *Store) RunEvents(ctx context.Context, run int64) ([]events.Event, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, run_id, ts, st, beat, type, COALESCE(call_id, ''), data::text
		FROM events WHERE tenant_id = $1 AND run_id = $2 ORDER BY id`, s.Tenant, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []events.Event
	for rows.Next() {
		var e events.Event
		var ts time.Time
		var data string
		if err := rows.Scan(&e.ID, &e.Run, &ts, &e.ST, &e.Beat, &e.Type, &e.Call, &data); err != nil {
			return nil, err
		}
		e.TS = ts.UTC().Format("2006-01-02T15:04:05.000Z")
		e.At = ts
		e.Data = json.RawMessage(data)
		out = append(out, e)
	}
	return out, rows.Err()
}

// --- reference data ---

type Agent struct {
	ID, Name, Short, Team, VoiceID string
}

func (s *Store) UpsertAgents(ctx context.Context, agents []Agent) error {
	b := &pgx.Batch{}
	for _, a := range agents {
		b.Queue(`INSERT INTO agents (tenant_id, id, name, short, team, voice_id) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, id) DO UPDATE SET name=EXCLUDED.name, short=EXCLUDED.short, team=EXCLUDED.team, voice_id=EXCLUDED.voice_id`,
			s.Tenant, a.ID, a.Name, a.Short, a.Team, a.VoiceID)
	}
	return s.DB.SendBatch(ctx, b).Close()
}

func (s *Store) UpsertTaxonomy(ctx context.Context, raw []byte) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO taxonomy (tenant_id, body) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET body = EXCLUDED.body`, s.Tenant, json.RawMessage(raw))
	return err
}

// Exec runs a statement (small helpers in other packages).
func (s *Store) Exec(ctx context.Context, sql string, args ...any) error {
	_, err := s.DB.Exec(ctx, sql, args...)
	return err
}
