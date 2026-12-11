package seed_test

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"linka/internal/assist"
	"linka/internal/config"
	"linka/internal/dataset"
	"linka/internal/db"
	"linka/internal/embed"
	"linka/internal/events"
	"linka/internal/fakemodels"
	"linka/internal/llm"
	"linka/internal/pipeline"
	"linka/internal/rag"
	"linka/internal/seed"
	"linka/internal/store"
)

type collect struct{ evs []events.Event }

func (c *collect) Write(ev events.Event) { c.evs = append(c.evs, ev) }
func (c *collect) NewRun(int64)          {}
func (c *collect) types() map[string]int {
	m := map[string]int{}
	for _, e := range c.evs {
		m[e.Type]++
	}
	return m
}

type nullSink struct{ done rag.Done }

func (n *nullSink) Token(string)             {}
func (n *nullSink) Citations([]rag.Citation) {}
func (n *nullSink) Done(d rag.Done)          { n.done = d }
func (n *nullSink) Error(err error)          { n.done.Answer = "ERROR " + err.Error() }

// TestEndToEnd seeds the fixture dataset with fake models into LINKA_TEST_DB (a scratch
// database: it is wiped) and runs H1 → index → hint for H2 → template wave → runbook → approval.
func TestEndToEnd(t *testing.T) {
	dsn := os.Getenv("LINKA_TEST_DB")
	if dsn == "" {
		t.Skip("LINKA_TEST_DB not set")
	}
	ctx := context.Background()
	models := httptest.NewServer(fakemodels.Handler())
	defer models.Close()

	if err := db.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tenant := "test-e2e"
	for _, tbl := range []string{"calls", "segments", "analyses", "call_chunks", "solutions", "clusters", "runbooks", "kb_docs",
		"kb_chunks", "events", "qa_log", "day_template", "day_template_chunks", "agents", "taxonomy", "runs"} {
		if _, err := pool.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tenant); err != nil {
			t.Fatal(tbl, err)
		}
	}
	cfg := config.Defaults()
	cfg.Tenant = tenant
	cfg.Cluster.TauCluster = 0.6 // fake bag-of-words vectors are less similar than real embeddings
	cfg.Assist.TauShow = 0.30
	cfg.Assist.MinIntervalS = 0
	cfg.ReportDir = t.TempDir()
	ds, err := dataset.Load("../testdata/dataset")
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(pool, tenant)
	l := llm.New(models.URL+"/v1", "fake", 4, 10*time.Second)
	e := embed.New(models.URL+"/v1", "fake", "Najdi případ", fakemodels.Dim)

	batch := pipeline.NewProcessor(cfg, st, l, e, nil, ds)
	sd := &seed.Seeder{DS: ds, Store: st, Proc: batch, Emb: e, Opt: seed.Options{Workers: 4, ReportDir: cfg.ReportDir}}
	if err := sd.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sd.Run(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	tpls, err := st.Templates(ctx)
	if err != nil || len(tpls) != 10 {
		t.Fatalf("templates %d %v", len(tpls), err)
	}

	bus := events.NewBus(tenant, 0, nil, nil)
	defer bus.Close()
	col := &collect{}
	bus.AddSink(col)
	proc := pipeline.NewProcessor(cfg, st, l, e, bus, ds)
	run, err := st.NewRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.SetRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	bus.NewRun(run, nil)
	bus.SetScene(50858, "B1")

	h1 := ds.DayCall("c-00412")
	segs := pipeline.SegmentsFromTurns(h1.Turns, nil)
	if err := proc.PostCall(ctx, h1, segs, time.Now()); err != nil {
		t.Fatal(err)
	}
	ty := col.types()
	for _, k := range []string{"call.analyzed", "rag.indexed", "cluster.updated", "call.completed", "metrics.snapshot"} {
		if ty[k] == 0 {
			t.Fatalf("missing %s: %v", k, ty)
		}
	}
	// T7: no unmasked customer data of the hero in the index.
	var leaks int
	pool.QueryRow(ctx, `SELECT count(*) FROM call_chunks WHERE tenant_id=$1 AND call_id='c-00412'
		AND (text ILIKE '%Vrba%' OR text LIKE '%81234567%' OR text ILIKE '%osm jedna dva%')`, tenant).Scan(&leaks)
	if leaks > 0 {
		t.Fatalf("%d index chunks contain hero PII", leaks)
	}

	// H2: the hint comes from H1.
	bus.SetScene(50990, "B5")
	var hint map[string]any
	h := &assist.Hinter{Cfg: cfg.Assist, Run: run, CallID: "c-00431", Search: st, Emb: e,
		SceneST: func() float64 { return 50990 }, Publish: func(c string, d map[string]any) {
			if hint == nil {
				hint = d
			}
		}}
	h.OnCustomerSegment(ctx, "Dobrý den, nejde mi internet a nejde ani televize, na modemu bliká oranžová kontrolka.", time.Now())
	if hint == nil {
		t.Fatal("H2 got no hint")
	}
	qv, _ := e.EmbedQuery(ctx, "Dobrý den, nejde mi internet a nejde ani televize, na modemu bliká oranžová kontrolka.")
	cands, _ := st.SearchSolutions(ctx, run, qv, 3)
	found := false
	for _, c := range cands {
		found = found || c.ID == "sol-c-00412"
	}
	if !found {
		t.Fatalf("H1 solution not in top 3 for the H2 query: %+v", cands)
	}

	// Background wave: complete all templates; incident and runbook appear.
	bus.SetScene(52800, "B6")
	for _, tp := range tpls {
		if err := proc.CompleteTemplate(ctx, tp, ds.DayCall(tp.CallID)); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && (col.types()["runbook.drafted"] == 0 || col.types()["incident.detected"] == 0) {
		time.Sleep(50 * time.Millisecond)
	}
	ty = col.types()
	if ty["runbook.drafted"] == 0 || ty["incident.detected"] == 0 {
		for _, ev := range col.evs {
			if ev.Type == "cluster.updated" {
				t.Log(string(ev.Data))
			}
		}
		t.Fatalf("no runbook/incident: %v", ty)
	}
	// Customer bot does not know the runbook before approval, does after.
	svc := &rag.Service{Store: st, LLM: l, Emb: e, Run: func() int64 { return run }}
	ask := func(bot string) string {
		s := &nullSink{}
		svc.Chat(ctx, bot, []llm.Message{{Role: "user", Content: "Nejde mi internet, modem bliká oranžově."}}, s)
		return s.done.Answer
	}
	if a := ask("customer"); strings.Contains(a, "RB-") {
		t.Fatalf("customer bot knows runbook before approval: %s", a)
	}
	if _, err := proc.ApproveRunbook(ctx, "RB-1", "test"); err != nil {
		t.Fatal(err)
	}
	if a := ask("customer"); !strings.Contains(a, "RB-1") {
		t.Fatalf("customer bot should cite RB-1 after approval: %s", a)
	}
	if a := ask("internal"); strings.Contains(a, "ERROR") {
		t.Fatal(a)
	}
	// Ask the call: valid refs only.
	s := &nullSink{}
	svc.AskCall(ctx, "c-00412", "Jaký modem zákazník má?", "call", s)
	if !strings.Contains(s.done.Answer, "[s") {
		t.Fatalf("ask answer: %q", s.done.Answer)
	}
	// Reset removes the run's rows.
	if err := st.DeleteRun(ctx, run); err != nil {
		t.Fatal(err)
	}
}
