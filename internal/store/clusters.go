package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"linka/internal/model"
)

// ClusterRow is a persisted cluster.
type ClusterRow struct {
	ID, Label, Status  string
	ClusterKey         *string
	Centroid           []float32
	N, Count, Resolved int
	CreatedST          *float64
	IncidentID         *string
}

func (s *Store) UpsertCluster(ctx context.Context, run int64, c *ClusterRow) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO clusters (tenant_id, run_id, id, label, status, cluster_key, centroid, n_centroid,
		count, resolved_count, created_st, incident_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (tenant_id, run_id, id) DO UPDATE SET label=EXCLUDED.label, status=EXCLUDED.status, centroid=EXCLUDED.centroid,
		n_centroid=EXCLUDED.n_centroid, count=EXCLUDED.count, resolved_count=EXCLUDED.resolved_count, incident_id=EXCLUDED.incident_id`,
		s.Tenant, run, c.ID, c.Label, c.Status, c.ClusterKey, vec(c.Centroid), c.N, c.Count, c.Resolved, c.CreatedST, c.IncidentID)
	if err != nil {
		return fmt.Errorf("upsert cluster %s: %w", c.ID, err)
	}
	return nil
}

func (s *Store) Clusters(ctx context.Context, run int64) ([]ClusterRow, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, label, status, cluster_key, centroid, n_centroid, count, resolved_count, created_st, incident_id
		FROM clusters WHERE tenant_id=$1 AND run_id=$2 ORDER BY id`, s.Tenant, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClusterRow
	for rows.Next() {
		var c ClusterRow
		var v pgvector.Vector
		var cst *float32
		if err := rows.Scan(&c.ID, &c.Label, &c.Status, &c.ClusterKey, &v, &c.N, &c.Count, &c.Resolved, &cst, &c.IncidentID); err != nil {
			return nil, err
		}
		c.Centroid = v.Slice()
		if cst != nil {
			f := float64(*cst)
			c.CreatedST = &f
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteClusters removes the clusters of a run (seed rebuilds run 0 clusters).
func (s *Store) DeleteClusters(ctx context.Context, run int64) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM clusters WHERE tenant_id=$1 AND run_id=$2`, s.Tenant, run)
	return err
}

// Affected are SQL aggregates of a cluster's calls for the incident card (plan §7.4).
type Affected struct {
	Count         int       `json:"count"`
	Device        *string   `json:"device"`
	DeviceShare   float64   `json:"device_share"`
	Firmware      *string   `json:"firmware"`
	FirmwareShare float64   `json:"firmware_share"`
	Regions       []string  `json:"regions"`
	RegionShares  []float64 `json:"region_shares"`
	FirstSeenST   float64   `json:"first_seen_st"`
	Resolved      int       `json:"resolved"`
}

// ClusterAffected computes the incident aggregates in SQL.
func (s *Store) ClusterAffected(ctx context.Context, run int64, clusterID string) (*Affected, error) {
	a := &Affected{}
	var first float64
	err := s.DB.QueryRow(ctx, `SELECT count(*), COALESCE(min(t_start), 0)::float8, count(*) FILTER (WHERE resolved)
		FROM calls WHERE tenant_id=$1 AND run_id=$2 AND cluster_id=$3`, s.Tenant, run, clusterID).Scan(&a.Count, &first, &a.Resolved)
	if err != nil {
		return nil, err
	}
	a.FirstSeenST = first
	if a.Count == 0 {
		return a, nil
	}
	top := func(col string) (*string, float64, error) {
		var v *string
		var share float64
		err := s.DB.QueryRow(ctx, `SELECT `+col+`, count(*)::float8 / $4 FROM calls
			WHERE tenant_id=$1 AND run_id=$2 AND cluster_id=$3 AND `+col+` IS NOT NULL
			GROUP BY `+col+` ORDER BY count(*) DESC, `+col+` LIMIT 1`, s.Tenant, run, clusterID, float64(a.Count)).Scan(&v, &share)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, nil
		}
		return v, round2(share), err
	}
	if a.Device, a.DeviceShare, err = top("device"); err != nil {
		return nil, err
	}
	if a.Firmware, a.FirmwareShare, err = top("firmware"); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT region, count(*)::float8 / $4 FROM calls
		WHERE tenant_id=$1 AND run_id=$2 AND cluster_id=$3 AND region IS NOT NULL
		GROUP BY region ORDER BY count(*) DESC, region LIMIT 3`, s.Tenant, run, clusterID, float64(a.Count))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		var sh float64
		if err := rows.Scan(&r, &sh); err != nil {
			return nil, err
		}
		a.Regions = append(a.Regions, r)
		a.RegionShares = append(a.RegionShares, round2(sh))
	}
	return a, rows.Err()
}

// ResolvedClusterCalls returns resolved calls of a cluster with their analyses (runbook input).
type ClusterCall struct {
	CallID   string
	Analysis model.Analysis
	StEnd    float64
}

func (s *Store) ResolvedClusterCalls(ctx context.Context, run int64, clusterID string, limit int) ([]ClusterCall, error) {
	rows, err := s.DB.Query(ctx, `SELECT c.id, a.body, COALESCE(c.st_end, 0) FROM calls c
		JOIN analyses a ON a.tenant_id=c.tenant_id AND a.run_id=c.run_id AND a.call_id=c.id
		WHERE c.tenant_id=$1 AND c.run_id=$2 AND c.cluster_id=$3 AND (a.body->>'resolved')::boolean
		ORDER BY c.st_end LIMIT $4`, s.Tenant, run, clusterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClusterCall
	for rows.Next() {
		var cc ClusterCall
		var body []byte
		var st float32
		if err := rows.Scan(&cc.CallID, &body, &st); err != nil {
			return nil, err
		}
		cc.StEnd = float64(st)
		if err := json.Unmarshal(body, &cc.Analysis); err != nil {
			return nil, err
		}
		out = append(out, cc)
	}
	return out, rows.Err()
}

// --- runbooks ---

func (s *Store) InsertRunbook(ctx context.Context, run int64, rb *model.Runbook) error {
	body, _ := json.Marshal(rb)
	_, err := s.DB.Exec(ctx, `INSERT INTO runbooks (tenant_id, run_id, id, version, cluster_id, body) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, run_id, id, version) DO UPDATE SET body=EXCLUDED.body`,
		s.Tenant, run, rb.RunbookID, rb.Version, rb.ClusterID, json.RawMessage(body))
	return err
}

// Runbook returns the latest version of a runbook (nil if missing).
func (s *Store) Runbook(ctx context.Context, run int64, id string) (*model.Runbook, error) {
	var body []byte
	var by *string
	err := s.DB.QueryRow(ctx, `SELECT body, approved_by FROM runbooks WHERE tenant_id=$1 AND run_id=$2 AND id=$3
		ORDER BY version DESC LIMIT 1`, s.Tenant, run, id).Scan(&body, &by)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rb model.Runbook
	if err := json.Unmarshal(body, &rb); err != nil {
		return nil, err
	}
	rb.ApprovedBy = by
	return &rb, nil
}

func (s *Store) ApproveRunbook(ctx context.Context, run int64, id string, version int, by string) error {
	_, err := s.DB.Exec(ctx, `UPDATE runbooks SET approved_by=$5, approved_at=now() WHERE tenant_id=$1 AND run_id=$2 AND id=$3 AND version=$4`,
		s.Tenant, run, id, version, by)
	return err
}
