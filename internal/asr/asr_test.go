package asr

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	cases := map[string]string{
		"  Dobrý den.  ":                     "Dobrý den.",
		"Titulky vytvořil JohnyX":            "",
		"dvojím dvojím dvojím dvojím dvojím": "",
		"to to je ono":                       "to to je ono",
		"Více na www.example.cz":             "",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q)=%q want %q", in, got, want)
		}
	}
}

func TestTranscribeSendsPrompt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(1 << 20)
		if r.FormValue("prompt") == "" || r.FormValue("language") != "cs" || r.FormValue("temperature") != "0" {
			t.Errorf("form %v", r.Form)
		}
		f, _, _ := r.FormFile("file")
		b, _ := io.ReadAll(f)
		if !strings.HasPrefix(string(b), "RIFF") {
			t.Error("no wav")
		}
		w.Write([]byte(`{"text":" Dobrý den. "}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "m", "cs", "Jiskra Mobil")
	got, err := c.Transcribe(context.Background(), []byte("RIFFxxxx"))
	if err != nil || got != "Dobrý den." {
		t.Fatalf("%q %v", got, err)
	}
}
