// Package config loads deploy/linka.yaml with an optional local overlay and env overrides.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

type LLM struct {
	BaseURL     string `yaml:"base_url"`
	Model       string `yaml:"model"`
	Concurrency int    `yaml:"concurrency"`
	TimeoutS    int    `yaml:"timeout_s"`
}

type Embed struct {
	BaseURL          string `yaml:"base_url"`
	Model            string `yaml:"model"`
	Dim              int    `yaml:"dim"`
	QueryInstruction string `yaml:"query_instruction"`
}

type ASR struct {
	BaseURL  string `yaml:"base_url"`
	Model    string `yaml:"model"`
	Language string `yaml:"language"`
	Prompt   string `yaml:"prompt"`
}

type GPU struct {
	PriceCZKPerHour float64 `yaml:"price_czk_per_hour"`
}

type Assist struct {
	TauShow      float64 `yaml:"tau_show"`
	MinWords     int     `yaml:"min_words"`
	WindowWords  int     `yaml:"window_words"`
	MinIntervalS float64 `yaml:"min_interval_s"`
}

type Cluster struct {
	TauCluster float64 `yaml:"tau_cluster"`
}

// Audio holds the cutter thresholds (plan §7.1; noise_db measured on the dataset, see docs).
type Audio struct {
	NoiseDB float64 `yaml:"noise_db"`
	MinSilS float64 `yaml:"min_silence_s"`
}

type Director struct {
	KeyEnv string `yaml:"key_env"`
}

type Config struct {
	Tenant  string `yaml:"tenant"`
	Listen  string `yaml:"listen"`
	Dataset string `yaml:"dataset"`
	DB      struct {
		URL string `yaml:"url"`
	} `yaml:"db"`
	LLM       LLM      `yaml:"llm"`
	Embed     Embed    `yaml:"embed"`
	ASR       ASR      `yaml:"asr"`
	DCGMURL   string   `yaml:"dcgm_url"`
	GPU       GPU      `yaml:"gpu"`
	Assist    Assist   `yaml:"assist"`
	Cluster   Cluster  `yaml:"cluster"`
	Audio     Audio    `yaml:"audio"`
	Director  Director `yaml:"director"`
	JoinURL   string   `yaml:"join_url"`
	ReportDir string   `yaml:"report_dir"`
	// BundleDir is served under /replay/ for "Přepnout na záznam" (api.md 1.1).
	BundleDir string `yaml:"bundle_dir"`

	// DirectorKey is read from the env var named by Director.KeyEnv, never from a file.
	DirectorKey string `yaml:"-"`
	// Path is the main config file used.
	Path string `yaml:"-"`
}

// Defaults returns a config usable in tests without any file.
func Defaults() *Config {
	c := &Config{
		Tenant:    "jiskra",
		Listen:    ":8700",
		Dataset:   "./dataset",
		LLM:       LLM{Model: "qwen3-30b-a3b", Concurrency: 16, TimeoutS: 60},
		Embed:     Embed{Model: "qwen3-embed", Dim: 1024},
		ASR:       ASR{Language: "cs"},
		GPU:       GPU{PriceCZKPerHour: 55},
		Assist:    Assist{TauShow: 0.62, MinWords: 12, WindowWords: 60, MinIntervalS: 2},
		Cluster:   Cluster{TauCluster: 0.80},
		Audio:     Audio{NoiseDB: -30, MinSilS: 0.35},
		Director:  Director{KeyEnv: "LINKA_DIRECTOR_KEY"},
		ReportDir: "report",
		BundleDir: "bundle",
	}
	c.DB.URL = "postgres://linka:linka@127.0.0.1:15432/linka?sslmode=disable"
	return c
}

// Load reads path, then overlays <dir>/linka.local.yaml if present (or LINKA_CONFIG_LOCAL),
// then applies env overrides.
func Load(path string) (*Config, error) {
	c := Defaults()
	if path != "" {
		if err := overlay(c, path); err != nil {
			return nil, err
		}
		c.Path = path
		local := os.Getenv("LINKA_CONFIG_LOCAL")
		if local == "" {
			local = filepath.Join(filepath.Dir(path), "linka.local.yaml")
		}
		if _, err := os.Stat(local); err == nil {
			if err := overlay(c, local); err != nil {
				return nil, err
			}
		}
	}
	applyEnv(c)
	return c, nil
}

func overlay(c *Config, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("config %s: %w", path, err)
	}
	if err := yaml.Unmarshal(b, c); err != nil {
		return fmt.Errorf("config %s: %w", path, err)
	}
	return nil
}

func applyEnv(c *Config) {
	str := func(env string, dst *string) {
		if v := os.Getenv(env); v != "" {
			*dst = v
		}
	}
	flt := func(env string, dst *float64) {
		if v := os.Getenv(env); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				*dst = f
			}
		}
	}
	str("LINKA_TENANT", &c.Tenant)
	str("LINKA_LISTEN", &c.Listen)
	str("LINKA_DATASET", &c.Dataset)
	str("LINKA_DB_URL", &c.DB.URL)
	str("LINKA_LLM_URL", &c.LLM.BaseURL)
	str("LINKA_LLM_MODEL", &c.LLM.Model)
	str("LINKA_EMBED_URL", &c.Embed.BaseURL)
	str("LINKA_ASR_URL", &c.ASR.BaseURL)
	str("LINKA_DCGM_URL", &c.DCGMURL)
	str("LINKA_JOIN_URL", &c.JoinURL)
	str("LINKA_REPORT_DIR", &c.ReportDir)
	str("LINKA_BUNDLE_DIR", &c.BundleDir)
	flt("LINKA_TAU_SHOW", &c.Assist.TauShow)
	flt("LINKA_TAU_CLUSTER", &c.Cluster.TauCluster)
	flt("LINKA_GPU_PRICE", &c.GPU.PriceCZKPerHour)
	if c.Director.KeyEnv != "" {
		c.DirectorKey = os.Getenv(c.Director.KeyEnv)
	}
}
