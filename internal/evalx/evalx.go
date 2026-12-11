// Package evalx calibrates thresholds (plan §7.2, §7.4) and writes report/*.json.
package evalx

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"linka/internal/assist"
	"linka/internal/dataset"
	"linka/internal/embed"
	"linka/internal/model"
	"linka/internal/pipeline"
	"linka/internal/store"
)

type Evaluator struct {
	DS        *dataset.Dataset
	Store     *store.Store
	Emb       *embed.Client
	ReportDir string
}

// candidate is a solution with its truth key and availability time.
type candidate struct {
	model.Solution
	key   string
	avail float64 // scenario st from which it exists (template calls); -inf for run 0
}

func templateTruth(t *store.TemplateCall) (dataset.Call, error) {
	var c dataset.Call
	err := json.Unmarshal(t.Call, &c)
	return c, err
}

// HintRow is one eval query result.
type HintRow struct {
	ID       string  `json:"id"`
	Expected *string `json:"expected"`
	Top      string  `json:"top_solution"`
	TopKey   string  `json:"top_key"`
	Score    float64 `json:"score"`
}

type ThresholdStat struct {
	Tau         float64 `json:"tau"`
	Shown       int     `json:"shown"`
	Correct     int     `json:"correct"`
	Precision   float64 `json:"precision"`
	Coverage    float64 `json:"coverage"`
	FalseOnNull int     `json:"false_on_null"`
}

type HintsReport struct {
	N          int             `json:"n"`
	Expected   int             `json:"expected_non_null"`
	Thresholds []ThresholdStat `json:"thresholds"`
	ChosenTau  *float64        `json:"chosen_tau"`
	Rule       string          `json:"rule"`
	Rows       []HintRow       `json:"rows"`
	Model      string          `json:"embed_model"`
	MeasuredAt string          `json:"measured_at"`
}

// Hints evaluates eval/hints.jsonl against run-0 solutions plus resolved day-template calls
// that ended before the query call started.
func (e *Evaluator) Hints(ctx context.Context) (*HintsReport, error) {
	rows, err := e.DS.ReadEvalHints()
	if err != nil {
		return nil, fmt.Errorf("eval/hints.jsonl: %w", err)
	}
	tpls, err := e.Store.Templates(ctx)
	if err != nil {
		return nil, err
	}
	var tcands []candidate
	for _, t := range tpls {
		if t.SolEmbedding == nil {
			continue
		}
		c, err := templateTruth(t)
		if err != nil {
			continue
		}
		so := model.Solution{ID: "sol-" + t.CallID, SourceType: "call", SourceID: t.CallID, ResolvedST: t.StEnd, Steps: t.Analysis.ResolutionSteps, Embedding: t.SolEmbedding}
		tcands = append(tcands, candidate{Solution: so, key: c.Truth.ClusterKey, avail: t.StEnd})
	}
	queries := make([]string, len(rows))
	for i, r := range rows {
		queries[i] = e.Emb.Query(r.Query)
	}
	vecs, err := e.Emb.Embed(ctx, queries)
	if err != nil {
		return nil, err
	}
	rep := &HintsReport{N: len(rows), Rule: "nejnižší práh s přesností první karty ≥ 0,9", Model: e.Emb.Model, MeasuredAt: time.Now().Format(time.RFC3339)}
	for i, r := range rows {
		now := math.Inf(1)
		if dc := e.DS.DayCall(r.Call); dc != nil {
			now = float64(dc.TStart)
		}
		base, err := e.Store.SearchSolutions(ctx, 0, vecs[i], 20)
		if err != nil {
			return nil, err
		}
		var best *candidate
		bestScore := -1.0
		consider := func(c candidate) {
			if c.SourceID == r.Call || len(c.Steps) == 0 || c.avail > now {
				return
			}
			st := now
			if math.IsInf(st, 1) {
				st = c.ResolvedST + 1e6
			}
			if s := assist.Score(c.Solution, st); s > bestScore {
				cc := c
				best, bestScore = &cc, s
			}
		}
		for _, s := range base {
			consider(candidate{Solution: s, key: model.Str(s.ClusterKey), avail: math.Inf(-1)})
		}
		for _, c := range tcands {
			c.Cos = embed.Cosine(vecs[i], c.Embedding)
			consider(c)
		}
		row := HintRow{ID: r.ID, Expected: r.ExpectedClusterKey}
		if best != nil {
			row.Top, row.TopKey, row.Score = best.ID, best.key, math.Round(bestScore*1000)/1000
		}
		rep.Rows = append(rep.Rows, row)
		if r.ExpectedClusterKey != nil {
			rep.Expected++
		}
	}
	for tau := 0.40; tau <= 0.8001; tau += 0.01 {
		ts := ThresholdStat{Tau: math.Round(tau*100) / 100}
		for _, r := range rep.Rows {
			if r.Top == "" || r.Score < ts.Tau {
				continue
			}
			ts.Shown++
			if r.Expected == nil {
				ts.FalseOnNull++
			} else if *r.Expected == r.TopKey {
				ts.Correct++
			}
		}
		if ts.Shown > 0 {
			ts.Precision = round3(float64(ts.Correct) / float64(ts.Shown))
		}
		if rep.Expected > 0 {
			ts.Coverage = round3(float64(ts.Correct) / float64(rep.Expected))
		}
		rep.Thresholds = append(rep.Thresholds, ts)
	}
	for _, ts := range rep.Thresholds {
		if ts.Shown > 0 && ts.Precision >= 0.9 {
			v := ts.Tau
			rep.ChosenTau = &v
			break
		}
	}
	return rep, writeJSON(e.ReportDir, "hints_eval.json", rep)
}

type ClusterStat struct {
	Tau            float64 `json:"tau"`
	PairPrecision  float64 `json:"pair_precision"`
	PairRecall     float64 `json:"pair_recall"`
	F1             float64 `json:"f1"`
	Clusters       int     `json:"clusters"`
	IncidentPurity float64 `json:"incident_a_purity"`
	IncidentShare  float64 `json:"incident_a_in_main_cluster"`
	IncidentNew    bool    `json:"incident_a_cluster_emerging"`
}

type ClustersReport struct {
	N          int           `json:"n"`
	Stats      []ClusterStat `json:"thresholds"`
	ChosenTau  *float64      `json:"chosen_tau"`
	Rule       string        `json:"rule"`
	MeasuredAt string        `json:"measured_at"`
}

// Clusters replays the day template through the online clusterer for several thresholds and
// compares assignments with truth.cluster_key.
func (e *Evaluator) Clusters(ctx context.Context) (*ClustersReport, error) {
	known, err := e.Store.Clusters(ctx, 0)
	if err != nil {
		return nil, err
	}
	tpls, err := e.Store.Templates(ctx)
	if err != nil {
		return nil, err
	}
	type item struct {
		key string
		sig []float32
		st  float64
		res bool
	}
	var items []item
	for _, t := range tpls {
		c, err := templateTruth(t)
		if err != nil || c.Truth.ClusterKey == "" {
			continue
		}
		items = append(items, item{c.Truth.ClusterKey, t.SigEmbedding, t.StEnd, t.Analysis.Resolved})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].st < items[j].st })
	rep := &ClustersReport{N: len(items), Rule: "nejvyšší F1 párů, při kterém incident A tvoří nový (emerging) cluster s ≥ 80 % jeho hovorů",
		MeasuredAt: time.Now().Format(time.RFC3339)}
	bestF1 := -1.0
	for tau := 0.60; tau <= 0.9501; tau += 0.01 {
		rows := make([]store.ClusterRow, len(known))
		for i, k := range known {
			rows[i] = k
			rows[i].Centroid = append([]float32(nil), k.Centroid...)
		}
		cl := pipeline.NewClusterer(tau, rows)
		assigned := make([]string, len(items))
		status := map[string]string{}
		for i, it := range items {
			a := cl.Assign(fmt.Sprint(i), it.sig, "", it.res, it.st)
			assigned[i] = a.Cluster.ID
			status[a.Cluster.ID] = a.Cluster.Status
		}
		var tp, fp, fn float64
		for i := range items {
			for j := i + 1; j < len(items); j++ {
				same, truth := assigned[i] == assigned[j], items[i].key == items[j].key
				switch {
				case same && truth:
					tp++
				case same && !truth:
					fp++
				case !same && truth:
					fn++
				}
			}
		}
		s := ClusterStat{Tau: math.Round(tau*100) / 100}
		if tp+fp > 0 {
			s.PairPrecision = round3(tp / (tp + fp))
		}
		if tp+fn > 0 {
			s.PairRecall = round3(tp / (tp + fn))
		}
		if s.PairPrecision+s.PairRecall > 0 {
			s.F1 = round3(2 * s.PairPrecision * s.PairRecall / (s.PairPrecision + s.PairRecall))
		}
		ids := map[string]bool{}
		for _, a := range assigned {
			ids[a] = true
		}
		s.Clusters = len(ids)
		// Incident A: main cluster of A calls.
		cnt := map[string]int{}
		nA := 0
		for i, it := range items {
			if it.key == "A" {
				cnt[assigned[i]]++
				nA++
			}
		}
		main, mainN := "", 0
		for id, n := range cnt {
			if n > mainN {
				main, mainN = id, n
			}
		}
		if nA > 0 {
			s.IncidentShare = round3(float64(mainN) / float64(nA))
			total := 0
			for _, a := range assigned {
				if a == main {
					total++
				}
			}
			s.IncidentPurity = round3(float64(mainN) / float64(total))
			s.IncidentNew = status[main] == "emerging"
		}
		rep.Stats = append(rep.Stats, s)
		ok := nA == 0 || (s.IncidentNew && s.IncidentShare >= 0.8)
		if ok && s.F1 > bestF1 {
			bestF1 = s.F1
			v := s.Tau
			rep.ChosenTau = &v
		}
	}
	return rep, writeJSON(e.ReportDir, "clusters_eval.json", rep)
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

func writeJSON(dir, name string, v any) error {
	if dir == "" {
		dir = "report"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o644)
}
