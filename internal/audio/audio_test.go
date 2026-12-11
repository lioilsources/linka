package audio

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseSilenceAndSpeech(t *testing.T) {
	out := `[silencedetect @ 0x1] silence_start: 0
[silencedetect @ 0x1] silence_end: 0.6 | silence_duration: 0.6
[silencedetect @ 0x1] silence_start: 4.9
[silencedetect @ 0x1] silence_end: 5.1 | silence_duration: 0.2
[silencedetect @ 0x1] silence_start: 8
[silencedetect @ 0x1] silence_end: 8.2 | silence_duration: 0.2
[silencedetect @ 0x1] silence_start: 8.5
[silencedetect @ 0x1] silence_end: 12
[silencedetect @ 0x1] silence_start: 12.3`
	sil := ParseSilence(out)
	if len(sil) != 5 || !math.IsInf(sil[4].T1, 1) {
		t.Fatalf("%+v", sil)
	}
	sp := SpeechFromSilence(sil, 20, DefaultParams)
	// 0.6-4.9 and 5.1-8.0 merge (gap 0.2), 8.2-8.5 merges too (gap 0.2) → 0.6-8.5; 12-12.3 dropped (<0.4)
	if len(sp) != 1 || sp[0].T0 != 0.6 || sp[0].T1 != 8.5 {
		t.Fatalf("%+v", sp)
	}
}

func TestWAVRoundTripAndCut(t *testing.T) {
	rate := 16000
	// left: tone 1-3 s; right: tone 4-6 s; 8 s total
	n := 8 * rate
	st := make([]int16, 2*n)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(rate)
		v := int16(8000 * math.Sin(2*math.Pi*440*t))
		if t >= 1 && t < 3 {
			st[2*i] = v
		}
		if t >= 4 && t < 6 {
			st[2*i+1] = v
		}
	}
	wav := encodeStereo(st, rate)
	pcm, err := ReadWAV(wav)
	if err != nil || pcm.Rate != rate || len(pcm.Channels[0]) != n || pcm.Channels[1][int(4.5*float64(rate))+5] == 0 {
		t.Fatalf("%v %+v", err, pcm.Rate)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "x.wav")
	os.WriteFile(path, wav, 0o644)
	segs, dur, err := Cut(context.Background(), path, DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	if dur != 8 || len(segs) != 2 || segs[0].Speaker != "agent" || segs[1].Speaker != "customer" ||
		math.Abs(segs[0].T0-1) > 0.05 || math.Abs(segs[1].T1-6) > 0.05 {
		t.Fatalf("dur %v segs %+v", dur, segs)
	}
}

func encodeStereo(s []int16, rate int) []byte {
	mono := EncodeWAV(s, rate) // same layout, then patch the header to 2 channels
	mono[22] = 2
	byteRate := rate * 4
	mono[28], mono[29], mono[30], mono[31] = byte(byteRate), byte(byteRate>>8), byte(byteRate>>16), byte(byteRate>>24)
	mono[32] = 4
	return mono
}
