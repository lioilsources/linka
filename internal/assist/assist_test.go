package assist

import (
	"context"
	"math"
	"testing"
	"time"

	"linka/internal/config"
	"linka/internal/model"
)

type fakeSearch struct{ sols []model.Solution }

func (f *fakeSearch) SearchSolutions(ctx context.Context, run int64, q []float32, k int) ([]model.Solution, error) {
	return f.sols, nil
}

type fakeEmb struct{}

func (fakeEmb) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return []float32{1}, nil
}

func TestScore(t *testing.T) {
	s := model.Solution{SourceType: "call", Cos: 0.7, ResolvedST: 1000}
	if got := Score(s, 1000); math.Abs(got-0.77) > 1e-9 {
		t.Fatalf("fresh call: %v", got)
	}
	s.SourceType = "runbook"
	if got := Score(s, 1000+3600*100); math.Abs(got-0.805) > 1e-3 {
		t.Fatalf("old runbook: %v", got)
	}
}

func TestHinterShowReplaceMax2(t *testing.T) {
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	fs := &fakeSearch{}
	var got []map[string]any
	h := &Hinter{
		Cfg: config.Assist{TauShow: 0.6, MinWords: 3, WindowWords: 60, MinIntervalS: 0}, CallID: "c-2",
		Search: fs, Emb: fakeEmb{}, SceneST: func() float64 { return 50000 },
		Now: func() time.Time { return now }, Publish: func(c string, d map[string]any) { got = append(got, d) },
	}
	sol := func(id string, cos float64) model.Solution {
		return model.Solution{ID: id, SourceID: id, SourceType: "call", Cos: cos, ResolvedST: -1e6, Steps: []string{"x"}}
	}
	ctx := context.Background()
	// below threshold, own call ignored
	fs.sols = []model.Solution{sol("a", 0.5), {ID: "own", SourceID: "c-2", SourceType: "call", Cos: 0.99, Steps: []string{"x"}}}
	h.OnCustomerSegment(ctx, "nejde mi internet", now)
	if len(got) != 0 {
		t.Fatalf("unexpected hint %v", got)
	}
	fs.sols = []model.Solution{sol("a", 0.7)}
	h.OnCustomerSegment(ctx, "bliká oranžově", now)
	fs.sols = []model.Solution{sol("a", 0.7), sol("b", 0.65)}
	h.OnCustomerSegment(ctx, "restart nepomohl", now)
	if len(got) != 2 || got[1]["solution_id"] != "b" {
		t.Fatalf("want two cards: %v", got)
	}
	fs.sols = []model.Solution{sol("c", 0.69)} // < 0.65+0.05: no replace
	h.OnCustomerSegment(ctx, "pořád", now)
	if len(got) != 2 {
		t.Fatal("should not replace below margin")
	}
	fs.sols = []model.Solution{sol("c", 0.72)}
	h.OnCustomerSegment(ctx, "pořád nic", now)
	if len(got) != 3 || got[2]["replaces"] == nil || *(got[2]["replaces"].(*string)) != got[1]["hint_id"] {
		t.Fatalf("replace lowest: %v", got)
	}
	if got[0]["agent_name"] != (*string)(nil) || got[0]["source_call"] != "a" {
		t.Fatalf("call fields: %v", got[0])
	}
}
