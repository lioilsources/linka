package asr

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"linka/internal/audio"
)

// TestTranscribeDataset transcribes a dataset call segment by segment when LINKA_TEST_ASR
// (base URL) and LINKA_TEST_WAV are set (dev check against the live Whisper).
func TestTranscribeDataset(t *testing.T) {
	url, wav := os.Getenv("LINKA_TEST_ASR"), os.Getenv("LINKA_TEST_WAV")
	if url == "" || wav == "" {
		t.Skip("LINKA_TEST_ASR / LINKA_TEST_WAV not set")
	}
	p := audio.DefaultParams
	segs, _, err := audio.Cut(context.Background(), wav, p)
	if err != nil {
		t.Fatal(err)
	}
	c := New(url, "deepdml/faster-whisper-large-v3-turbo-ct2", "cs", "Jiskra Mobil, Jiskra Doma, modem WX-300, Vzdálená správa, typ připojení VDSL, firmware")
	var total time.Duration
	for i, s := range segs {
		t0 := time.Now()
		text, err := c.Transcribe(context.Background(), s.WAV)
		d := time.Since(t0)
		total += d
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("%2d %-8s %6.2f-%6.2f %4dms  %s\n", i+1, s.Speaker, s.T0, s.T1, d.Milliseconds(), text)
	}
	fmt.Printf("total ASR %v for %d segments\n", total, len(segs))
}
