package api

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"linka/internal/events"
)

// GPUSampler reads the DCGM exporter and emits gpu.sample every 2 s (skipped while down).
type GPUSampler struct {
	URL  string
	HTTP *http.Client
	Bus  *events.Bus
}

// GPUSample is one reading.
type GPUSample struct {
	Util, MemUsedGB, MemTotalGB, PowerW float64
}

// ParseDCGM extracts GPU 0 metrics from Prometheus text.
func ParseDCGM(r io.Reader) (*GPUSample, error) {
	vals := map[string]float64{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		name := line
		if i := strings.IndexAny(line, "{ "); i >= 0 {
			name = line[:i]
		}
		switch name {
		case "DCGM_FI_DEV_GPU_UTIL", "DCGM_FI_DEV_FB_USED", "DCGM_FI_DEV_FB_FREE", "DCGM_FI_DEV_POWER_USAGE":
		default:
			continue
		}
		if _, seen := vals[name]; seen {
			continue // first GPU only
		}
		f := strings.Fields(line)
		v, err := strconv.ParseFloat(f[len(f)-1], 64)
		if err != nil {
			continue
		}
		vals[name] = v
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	util, ok := vals["DCGM_FI_DEV_GPU_UTIL"]
	if !ok {
		return nil, fmt.Errorf("dcgm: no GPU_UTIL metric")
	}
	used := vals["DCGM_FI_DEV_FB_USED"] / 1024
	total := used + vals["DCGM_FI_DEV_FB_FREE"]/1024
	r1 := func(f float64) float64 { return math.Round(f*10) / 10 }
	return &GPUSample{Util: r1(util), MemUsedGB: r1(used), MemTotalGB: r1(total), PowerW: r1(vals["DCGM_FI_DEV_POWER_USAGE"])}, nil
}

// Sample fetches one reading.
func (g *GPUSampler) Sample(ctx context.Context) (*GPUSample, error) {
	if g.URL == "" {
		return nil, fmt.Errorf("dcgm_url not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, g.URL, nil)
	hc := g.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dcgm status %d", res.StatusCode)
	}
	return ParseDCGM(res.Body)
}

// Run emits gpu.sample every interval until ctx ends.
func (g *GPUSampler) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s, err := g.Sample(ctx)
			if err != nil {
				continue
			}
			g.Bus.Publish("gpu.sample", "", events.M{"util": s.Util, "mem_used_gb": s.MemUsedGB, "mem_total_gb": s.MemTotalGB, "power_w": s.PowerW})
		}
	}
}
