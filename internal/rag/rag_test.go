package rag

import (
	"testing"

	"linka/internal/model"
)

func TestCleanRefs(t *testing.T) {
	valid := map[string]bool{"s2": true, "s5": true, "H-c-00412": true, "KB-07": true}
	got, used := CleanRefs("Modem WX-300 [s2]. Restart nepomohl [s5, s9]. Viz [H-c-00412][RB-1] a [KB-07] .", valid)
	want := "Modem WX-300 [s2]. Restart nepomohl [s5]. Viz [H-c-00412] a [KB-07]."
	if got != want {
		t.Fatalf("got %q", got)
	}
	if len(used) != 4 || used[0] != "s2" || used[3] != "KB-07" {
		t.Fatalf("used %v", used)
	}
}

func TestTopKNewerFirstOnTies(t *testing.T) {
	hits := []model.Hit{{Ref: "old", Cos: 0.8001, ST: 10}, {Ref: "new", Cos: 0.8002, ST: 50}, {Ref: "best", Cos: 0.9}}
	out := TopK(hits, 2)
	if out[0].Ref != "best" || out[1].Ref != "new" {
		t.Fatalf("%+v", out)
	}
}
