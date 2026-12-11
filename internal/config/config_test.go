package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOverlayEnv(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "linka.yaml")
	os.WriteFile(main, []byte("tenant: x\nllm:\n  base_url: http://a/v1\n  model: m\nassist:\n  tau_show: 0.5\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "linka.local.yaml"), []byte("llm:\n  base_url: http://b/v1\n"), 0o644)
	t.Setenv("LINKA_CONFIG_LOCAL", "")
	t.Setenv("LINKA_TAU_SHOW", "0.7")
	t.Setenv("LINKA_DIRECTOR_KEY", "k")
	c, err := Load(main)
	if err != nil {
		t.Fatal(err)
	}
	if c.Tenant != "x" || c.LLM.BaseURL != "http://b/v1" || c.LLM.Model != "m" || c.Assist.TauShow != 0.7 || c.DirectorKey != "k" || c.Assist.MinWords != 12 {
		t.Fatalf("%+v", c)
	}
}

func TestRepoConfigParses(t *testing.T) {
	t.Setenv("LINKA_CONFIG_LOCAL", filepath.Join(t.TempDir(), "none.yaml"))
	c, err := Load("../../deploy/linka.yaml")
	if err != nil || c.Embed.Dim != 1024 || c.Audio.NoiseDB == 0 {
		t.Fatalf("%+v %v", c, err)
	}
}
