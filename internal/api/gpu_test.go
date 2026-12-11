package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseDCGM(t *testing.T) {
	in := `# HELP DCGM_FI_DEV_GPU_UTIL x
DCGM_FI_DEV_GPU_UTIL{gpu="0",UUID="x"} 37
DCGM_FI_DEV_FB_USED{gpu="0"} 41267
DCGM_FI_DEV_FB_FREE{gpu="0"} 5325
DCGM_FI_DEV_POWER_USAGE{gpu="0"} 181.52
DCGM_FI_DEV_GPU_UTIL{gpu="1"} 99
`
	s, err := ParseDCGM(strings.NewReader(in))
	if err != nil || s.Util != 37 || s.MemUsedGB != 40.3 || s.MemTotalGB != 45.5 || s.PowerW != 181.5 {
		t.Fatalf("%v %+v", err, s)
	}
	if _, err := ParseDCGM(strings.NewReader("# nothing\n")); err == nil {
		t.Fatal("expected error")
	}
}

func TestStaticFallback(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":          {Data: []byte("shell")},
		"director.html":       {Data: []byte("dir")},
		"_app/immutable/a.js": {Data: []byte("js")},
	}
	h := StaticHandler(fsys)
	for path, want := range map[string]string{"/": "shell", "/director": "dir", "/join": "shell", "/_app/immutable/a.js": "js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || rec.Body.String() != want {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/_app/missing.js", nil))
	if rec.Code != 404 {
		t.Errorf("missing asset: %d", rec.Code)
	}
}
