// Command linka: the Linka call-center demo backend.
//
//	linka serve    [-config deploy/linka.yaml] [-dataset DIR] [-record recordings/x.jsonl]
//	linka seed     [-limit N] [-workers 16] [-force-kb] [-force-templates] [-skip-day]
//	linka eval     hints|clusters
//	linka bench    [-n 64]
//	linka warm-qa  -server http://127.0.0.1:8700 -phase before|after [-out qa_cache.json]
//	linka bundle   -recording recordings/x.jsonl -out bundle/ [-server …]
//	linka offline  -bundle ./bundle [-listen :8700]
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"linka/internal/asr"
	"linka/internal/config"
	"linka/internal/dataset"
	"linka/internal/db"
	"linka/internal/embed"
	"linka/internal/llm"
	"linka/internal/pipeline"
	"linka/internal/store"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: linka <serve|seed|eval|bench|warm-qa|bundle|offline> [flags]")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	level := slog.LevelInfo
	if os.Getenv("LINKA_DEBUG") != "" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "serve":
		err = cmdServe(ctx, args)
	case "seed":
		err = cmdSeed(ctx, args)
	case "eval":
		err = cmdEval(ctx, args)
	case "bench":
		err = cmdBench(ctx, args)
	case "warm-qa":
		err = cmdWarmQA(ctx, args)
	case "bundle":
		err = cmdBundle(ctx, args)
	case "offline":
		err = cmdOffline(ctx, args)
	case "fakemodels":
		err = cmdFakeModels(ctx, args)
	default:
		usage()
	}
	if err != nil {
		slog.Error(cmd+" failed", "err", err)
		os.Exit(1)
	}
}

// common flags and the wired dependencies.
type app struct {
	cfg   *config.Config
	ds    *dataset.Dataset
	st    *store.Store
	llm   *llm.Client
	emb   *embed.Client
	asr   *asr.Client
	proc  *pipeline.Processor
	close func()
}

type commonFlags struct {
	config  *string
	dataset *string
}

func addCommon(fs *flag.FlagSet) commonFlags {
	return commonFlags{
		config:  fs.String("config", "deploy/linka.yaml", "config file (a linka.local.yaml next to it is overlaid)"),
		dataset: fs.String("dataset", "", "dataset directory (overrides config)"),
	}
}

func loadConfig(cf commonFlags) (*config.Config, error) {
	cfg, err := config.Load(*cf.config)
	if err != nil {
		return nil, err
	}
	if *cf.dataset != "" {
		cfg.Dataset = *cf.dataset
	}
	return cfg, nil
}

func newApp(ctx context.Context, cf commonFlags, needDB bool) (*app, error) {
	cfg, err := loadConfig(cf)
	if err != nil {
		return nil, err
	}
	ds, err := dataset.Load(cfg.Dataset)
	if err != nil {
		return nil, fmt.Errorf("dataset %s: %w", cfg.Dataset, err)
	}
	a := &app{cfg: cfg, ds: ds, close: func() {}}
	a.llm = llm.New(cfg.LLM.BaseURL, cfg.LLM.Model, cfg.LLM.Concurrency, time.Duration(cfg.LLM.TimeoutS)*time.Second)
	a.emb = embed.New(cfg.Embed.BaseURL, cfg.Embed.Model, cfg.Embed.QueryInstruction, cfg.Embed.Dim)
	a.asr = asr.New(cfg.ASR.BaseURL, cfg.ASR.Model, cfg.ASR.Language, cfg.ASR.Prompt)
	if needDB {
		if err := db.Migrate(cfg.DB.URL); err != nil {
			// The extension must exist first; Open creates it, then retry.
			pool, oerr := db.Open(ctx, cfg.DB.URL)
			if oerr != nil {
				return nil, fmt.Errorf("%w (open: %v)", err, oerr)
			}
			pool.Close()
			if err := db.Migrate(cfg.DB.URL); err != nil {
				return nil, err
			}
		}
		pool, err := db.Open(ctx, cfg.DB.URL)
		if err != nil {
			return nil, err
		}
		a.st = store.New(pool, cfg.Tenant)
		a.close = pool.Close
	}
	return a, nil
}
