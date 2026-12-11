package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// TestCutDataset runs on a real dataset recording when LINKA_TEST_WAV is set (dev check).
func TestCutDataset(t *testing.T) {
	wav := os.Getenv("LINKA_TEST_WAV")
	if wav == "" {
		t.Skip("LINKA_TEST_WAV not set")
	}
	segs, dur, err := Cut(context.Background(), wav, DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	var turns []struct {
		Seq     int
		Speaker string
		T0, T1  float64
	}
	if b, err := os.ReadFile(wav[:len(wav)-4] + ".turns.json"); err == nil {
		json.Unmarshal(b, &turns)
	}
	fmt.Printf("duration %.2f s, %d segments, %d turns\n", dur, len(segs), len(turns))
	for i, s := range segs {
		tt := ""
		if i < len(turns) {
			tt = fmt.Sprintf("turn %s %.2f-%.2f", turns[i].Speaker, turns[i].T0, turns[i].T1)
		}
		fmt.Printf("%2d %-8s %6.2f-%6.2f  | %s\n", i+1, s.Speaker, s.T0, s.T1, tt)
	}
}
