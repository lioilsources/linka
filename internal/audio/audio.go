// Package audio cuts a stereo call recording into speech segments per channel (plan §7.1):
// ffmpeg silencedetect (-35 dB, >= 0.35 s), merge gaps < 0.35 s, drop < 0.4 s, split > 12 s
// at the quietest point. Segments are cut into memory as mono 16-bit WAV.
package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
)

// Params of the cutter.
type Params struct {
	NoiseDB   float64 // -35
	MinSilS   float64 // 0.35
	MergeGapS float64 // 0.35
	MinSegS   float64 // 0.4
	MaxSegS   float64 // 12
	PadS      float64 // padding added around each cut
}

var DefaultParams = Params{NoiseDB: -30, MinSilS: 0.35, MergeGapS: 0.35, MinSegS: 0.4, MaxSegS: 12, PadS: 0.15}

// Segment is one speech span of one channel.
type Segment struct {
	Speaker string  // agent (left) | customer (right)
	T0, T1  float64 // seconds from call start
	WAV     []byte  // mono s16 WAV at the source rate
}

// PCM is a decoded stereo recording.
type PCM struct {
	Rate     int
	Channels [][]int16 // [0]=left/agent, [1]=right/customer
}

func (p *PCM) Duration() float64 {
	if len(p.Channels) == 0 || p.Rate == 0 {
		return 0
	}
	return float64(len(p.Channels[0])) / float64(p.Rate)
}

// ReadWAV parses a PCM s16 WAV (mono or stereo).
func ReadWAV(b []byte) (*PCM, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("not a RIFF/WAVE file")
	}
	var ch, bits int
	var rate int
	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		body := pos + 8
		if body+size > len(b) {
			size = len(b) - body
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, errors.New("short fmt chunk")
			}
			format := binary.LittleEndian.Uint16(b[body:])
			ch = int(binary.LittleEndian.Uint16(b[body+2:]))
			rate = int(binary.LittleEndian.Uint32(b[body+4:]))
			bits = int(binary.LittleEndian.Uint16(b[body+14:]))
			if format != 1 && format != 0xFFFE {
				return nil, fmt.Errorf("unsupported wav format %d", format)
			}
		case "data":
			if bits != 16 || ch < 1 {
				return nil, fmt.Errorf("unsupported wav: %d bits, %d channels", bits, ch)
			}
			n := size / 2 / ch
			p := &PCM{Rate: rate, Channels: make([][]int16, ch)}
			for c := range ch {
				p.Channels[c] = make([]int16, n)
			}
			for i := range n {
				for c := range ch {
					off := body + (i*ch+c)*2
					p.Channels[c][i] = int16(binary.LittleEndian.Uint16(b[off:]))
				}
			}
			if ch == 1 {
				p.Channels = append(p.Channels, make([]int16, n))
			}
			return p, nil
		}
		pos = body + size + size%2
	}
	return nil, errors.New("wav: no data chunk")
}

// EncodeWAV writes mono s16 samples as a WAV file.
func EncodeWAV(samples []int16, rate int) []byte {
	var buf bytes.Buffer
	dataLen := len(samples) * 2
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVEfmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint32(rate))
	binary.Write(&buf, binary.LittleEndian, uint32(rate*2))
	binary.Write(&buf, binary.LittleEndian, uint16(2))
	binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(dataLen))
	binary.Write(&buf, binary.LittleEndian, samples)
	return buf.Bytes()
}

// Span is a time interval in seconds.
type Span struct{ T0, T1 float64 }

var (
	reSilStart = regexp.MustCompile(`silence_start: (-?[0-9.]+)`)
	reSilEnd   = regexp.MustCompile(`silence_end: (-?[0-9.]+)`)
)

// DetectSilence runs ffmpeg silencedetect on one channel (0 = left) and returns silences.
func DetectSilence(ctx context.Context, path string, channel int, p Params) ([]Span, error) {
	af := fmt.Sprintf("pan=mono|c0=c%d,silencedetect=noise=%gdB:d=%g", channel, p.NoiseDB, p.MinSilS)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostats", "-i", path, "-af", af, "-f", "null", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg silencedetect: %w: %.300s", err, stderr.String())
	}
	return ParseSilence(stderr.String()), nil
}

// ParseSilence parses silencedetect stderr output.
func ParseSilence(out string) []Span {
	starts := reSilStart.FindAllStringSubmatch(out, -1)
	ends := reSilEnd.FindAllStringSubmatch(out, -1)
	var spans []Span
	for i, s := range starts {
		t0, _ := strconv.ParseFloat(s[1], 64)
		t1 := math.Inf(1)
		if i < len(ends) {
			t1, _ = strconv.ParseFloat(ends[i][1], 64)
		}
		spans = append(spans, Span{max(t0, 0), t1})
	}
	return spans
}

// SpeechFromSilence returns the complement of silences within [0, dur], merged and filtered.
func SpeechFromSilence(sil []Span, dur float64, p Params) []Span {
	var speech []Span
	cur := 0.0
	for _, s := range sil {
		if s.T0 > cur {
			speech = append(speech, Span{cur, min(s.T0, dur)})
		}
		cur = math.Max(cur, s.T1)
	}
	if cur < dur {
		speech = append(speech, Span{cur, dur})
	}
	// Merge short gaps.
	var merged []Span
	for _, s := range speech {
		if n := len(merged); n > 0 && s.T0-merged[n-1].T1 < p.MergeGapS {
			merged[n-1].T1 = s.T1
			continue
		}
		merged = append(merged, s)
	}
	var out []Span
	for _, s := range merged {
		if s.T1-s.T0 >= p.MinSegS {
			out = append(out, s)
		}
	}
	return out
}

// splitLong splits spans longer than MaxSegS at the quietest 200 ms window.
func splitLong(sp Span, samples []int16, rate int, p Params) []Span {
	if sp.T1-sp.T0 <= p.MaxSegS {
		return []Span{sp}
	}
	win := int(0.2 * float64(rate))
	hop := int(0.02 * float64(rate))
	lo := int((sp.T0 + 2) * float64(rate))
	hi := int((sp.T1 - 2) * float64(rate))
	best, bestE := -1, math.MaxFloat64
	for i := lo; i+win <= hi && i+win <= len(samples); i += hop {
		var e float64
		for _, s := range samples[i : i+win] {
			e += float64(s) * float64(s)
		}
		if e < bestE {
			best, bestE = i, e
		}
	}
	if best < 0 {
		mid := (sp.T0 + sp.T1) / 2
		return append(splitLong(Span{sp.T0, mid}, samples, rate, p), splitLong(Span{mid, sp.T1}, samples, rate, p)...)
	}
	cut := (float64(best) + float64(win)/2) / float64(rate)
	return append(splitLong(Span{sp.T0, cut}, samples, rate, p), splitLong(Span{cut, sp.T1}, samples, rate, p)...)
}

// Cut loads path, detects speech per channel and returns segments sorted by end time.
func Cut(ctx context.Context, path string, p Params) ([]Segment, float64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("read audio: %w", err)
	}
	pcm, err := ReadWAV(raw)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", path, err)
	}
	dur := pcm.Duration()
	var segs []Segment
	for ch, speaker := range []string{"agent", "customer"} {
		sil, err := DetectSilence(ctx, path, ch, p)
		if err != nil {
			return nil, 0, err
		}
		for _, sp := range SpeechFromSilence(sil, dur, p) {
			for _, part := range splitLong(sp, pcm.Channels[ch], pcm.Rate, p) {
				a := max(0, int((part.T0-p.PadS)*float64(pcm.Rate)))
				b := min(len(pcm.Channels[ch]), int((part.T1+p.PadS)*float64(pcm.Rate)))
				segs = append(segs, Segment{
					Speaker: speaker, T0: round2(part.T0), T1: round2(part.T1),
					WAV: EncodeWAV(pcm.Channels[ch][a:b], pcm.Rate),
				})
			}
		}
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].T0 < segs[j].T0 })
	return segs, dur, nil
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
