package store

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// HistoryRow is a metadata-only historic call.
type HistoryRow struct {
	ID        string
	Date      string
	TStart    int
	DurationS float64
	AgentID   string
	Topic     string
	Region    string
	Device    *string
	Resolved  bool
	Incident  *string
}

// ReplaceHistory reloads all history rows (run 0, kind history) with COPY.
func (s *Store) ReplaceHistory(ctx context.Context, rows []HistoryRow) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM calls WHERE tenant_id=$1 AND run_id=0 AND kind='history'`, s.Tenant); err != nil {
		return err
	}
	src := make([][]any, len(rows))
	for i, r := range rows {
		date, err := parseDate(r.Date)
		if err != nil {
			return fmt.Errorf("history %s: %w", r.ID, err)
		}
		src[i] = []any{s.Tenant, int64(0), r.ID, date, int32(r.TStart), float32(r.DurationS), r.AgentID, r.Topic, r.Region, r.Device,
			r.Resolved, r.Incident, "history", "batch"}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"calls"}, []string{"tenant_id", "run_id", "id", "date", "t_start", "duration_s",
		"agent_id", "topic", "region", "device", "resolved", "incident", "kind", "source"}, pgx.CopyFromRows(src)); err != nil {
		return fmt.Errorf("copy history: %w", err)
	}
	return tx.Commit(ctx)
}

// Bucket is one baseline band point.
type Bucket struct {
	ST  int     `json:"st"`
	P10 float64 `json:"p10"`
	P50 float64 `json:"p50"`
	P90 float64 `json:"p90"`
}

// Baseline aggregates history for /api/state (contracts/api.md State.baseline).
type Baseline struct {
	BucketS    int                `json:"bucket_s"`
	Buckets    []Bucket           `json:"buckets"`
	TopicShare map[string]float64 `json:"topic_share"`
	AHTS       map[string]float64 `json:"aht_s"`
	Days       int                `json:"days"`
}

// ComputeBaseline: per 5-min bucket percentiles over history days with the same weekday as day,
// topic shares and median handle time per topic over all history.
func (s *Store) ComputeBaseline(ctx context.Context, day string, bucketS int) (*Baseline, error) {
	b := &Baseline{BucketS: bucketS, TopicShare: map[string]float64{}, AHTS: map[string]float64{}}
	rows, err := s.DB.Query(ctx, `SELECT date::text, (t_start / $3) * $3 AS b, count(*) FROM calls
		WHERE tenant_id=$1 AND run_id=0 AND kind='history' AND extract(isodow FROM date) = extract(isodow FROM $2::date)
		GROUP BY 1, 2`, s.Tenant, day, bucketS)
	if err != nil {
		return nil, err
	}
	counts := map[int]map[string]float64{}
	days := map[string]bool{}
	for rows.Next() {
		var d string
		var bk int
		var n float64
		if err := rows.Scan(&d, &bk, &n); err != nil {
			rows.Close()
			return nil, err
		}
		days[d] = true
		if counts[bk] == nil {
			counts[bk] = map[string]float64{}
		}
		counts[bk][d] = n
	}
	rows.Close()
	b.Days = len(days)
	if b.Days > 0 {
		for st := 0; st < 86400; st += bucketS {
			vals := make([]float64, 0, len(days))
			for d := range days {
				vals = append(vals, counts[st][d])
			}
			sort.Float64s(vals)
			b.Buckets = append(b.Buckets, Bucket{ST: st, P10: pct(vals, 0.1), P50: pct(vals, 0.5), P90: pct(vals, 0.9)})
		}
	}
	trows, err := s.DB.Query(ctx, `SELECT topic, count(*)::float8 / sum(count(*)) OVER (),
		percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_s)
		FROM calls WHERE tenant_id=$1 AND run_id=0 AND kind='history' AND topic IS NOT NULL GROUP BY topic`, s.Tenant)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var t string
		var share, aht float64
		if err := trows.Scan(&t, &share, &aht); err != nil {
			return nil, err
		}
		b.TopicShare[t] = math.Round(share*1000) / 1000
		b.AHTS[t] = math.Round(aht)
	}
	return b, trows.Err()
}

func pct(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	v := sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
	return math.Round(v*10) / 10
}

func parseDate(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}
