package evalx

import "testing"

func TestEditDistanceWER(t *testing.T) {
	ref := WERWords("Ve tři mám důležitý hovor.")
	hyp := WERWords("V3 mám důležitý hovor")
	if d := editDistance(ref, hyp); d != 2 {
		t.Fatalf("distance %d, want 2", d)
	}
	if d := editDistance(ref, ref); d != 0 {
		t.Fatalf("distance %d, want 0", d)
	}
	if d := editDistance(nil, ref); d != len(ref) {
		t.Fatalf("distance %d, want %d", d, len(ref))
	}
}
