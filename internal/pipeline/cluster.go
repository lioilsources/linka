package pipeline

import (
	"fmt"
	"sync"

	"linka/internal/embed"
	"linka/internal/store"
)

// centroidWindow caps the moving-average weight so the centroid keeps following new calls.
const centroidWindow = 20

// Cluster is the in-memory state of one cluster in a run.
type Cluster struct {
	store.ClusterRow
	Calls           []ClusterMember
	RunbookID       string
	RunbookVersion  int
	RunbookAtCount  int // resolved_count when the last version was drafted
	RunbookApproved bool

	// Incident state: suppressed = covered by KB/runbook; updates re-emit incident.detected.
	IncidentSuppressed bool
	IncidentInflight   bool
	IncidentLastST     float64
	IncidentCount      int
}

type ClusterMember struct {
	CallID   string
	ST       float64
	Resolved bool
}

// Clusterer assigns issue signatures to clusters (plan §7.4).
type Clusterer struct {
	mu     sync.Mutex
	tau    float64
	list   []*Cluster
	byID   map[string]*Cluster
	newSeq int
}

func NewClusterer(tau float64, rows []store.ClusterRow) *Clusterer {
	c := &Clusterer{tau: tau, byID: map[string]*Cluster{}}
	for _, r := range rows {
		cl := &Cluster{ClusterRow: r}
		c.list = append(c.list, cl)
		c.byID[r.ID] = cl
		if r.Status == "emerging" {
			c.newSeq++
		}
	}
	return c
}

// Assignment is the result of one cluster step.
type Assignment struct {
	Cluster *Cluster
	Created bool
	Cos     float64
}

// Assign puts a call into the nearest cluster (cos >= tau) or opens a new emerging cluster.
// It returns a snapshot copy safe to read after the lock.
func (c *Clusterer) Assign(callID string, sig []float32, label string, resolved bool, st float64) Assignment {
	c.mu.Lock()
	defer c.mu.Unlock()
	var best *Cluster
	bestCos := -1.0
	for _, cl := range c.list {
		if cos := embed.Cosine(sig, cl.Centroid); cos > bestCos {
			best, bestCos = cl, cos
		}
	}
	created := false
	if best == nil || bestCos < c.tau {
		c.newSeq++
		stc := st
		best = &Cluster{ClusterRow: store.ClusterRow{
			ID: fmt.Sprintf("cl-N%d", c.newSeq), Label: label, Status: "emerging",
			Centroid: append([]float32(nil), sig...), N: 0, CreatedST: &stc,
		}}
		c.list = append(c.list, best)
		c.byID[best.ID] = best
		created = true
		bestCos = 1
	}
	// Moving average of the centroid.
	n := float32(min(best.N, centroidWindow-1))
	if best.N > 0 {
		cen := make([]float32, len(best.Centroid))
		for i := range cen {
			cen[i] = (best.Centroid[i]*n + sig[i]) / (n + 1)
		}
		best.Centroid = embed.Normalize(cen)
	}
	best.N++
	best.Count++
	if resolved {
		best.Resolved++
	}
	best.Calls = append(best.Calls, ClusterMember{CallID: callID, ST: st, Resolved: resolved})
	return Assignment{Cluster: best, Created: created, Cos: bestCos}
}

// Get returns a cluster by id.
func (c *Clusterer) Get(id string) *Cluster {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.byID[id]
}

// With runs fn under the clusterer lock.
func (c *Clusterer) With(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fn()
}

// RecentCount counts calls of the cluster with st in (now-window, now].
func (cl *Cluster) RecentCount(now, window float64) int {
	n := 0
	for _, m := range cl.Calls {
		if m.ST > now-window && m.ST <= now {
			n++
		}
	}
	return n
}

// Snapshot returns a copy of the row for persistence/events.
func (c *Clusterer) Snapshot(id string) store.ClusterRow {
	c.mu.Lock()
	defer c.mu.Unlock()
	cl := c.byID[id]
	r := cl.ClusterRow
	r.Centroid = append([]float32(nil), cl.Centroid...)
	return r
}

// All returns snapshots of all clusters.
func (c *Clusterer) All() []store.ClusterRow {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]store.ClusterRow, len(c.list))
	for i, cl := range c.list {
		out[i] = cl.ClusterRow
	}
	return out
}
