package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"linka/internal/api"
	"linka/internal/events"
	"linka/internal/pipeline"
	"linka/internal/rag"
	"linka/internal/scenario"
	"linka/internal/webui"
)

func cmdServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cf := addCommon(fs)
	record := fs.String("record", "", "write a cassette of all events to this .jsonl file")
	listen := fs.String("listen", "", "listen address (overrides config)")
	fs.Parse(args)

	a, err := newApp(ctx, cf, true)
	if err != nil {
		return err
	}
	defer a.close()
	cfg := a.cfg
	if *listen != "" {
		cfg.Listen = *listen
	}
	if len(a.ds.Scenario.Beats) == 0 {
		return errors.New("dataset has no scenario.yaml beats")
	}
	if err := a.st.EnsureTenant(ctx, a.ds.Manifest.Brand); err != nil {
		return err
	}
	lastID, err := a.st.MaxEventID(ctx)
	if err != nil {
		return err
	}
	bus := events.NewBus(cfg.Tenant, lastID, a.st, nil)
	defer bus.Close()
	if *record != "" {
		if err := os.MkdirAll(filepath.Dir(*record), 0o755); err != nil {
			return err
		}
		rec := events.NewRecorder(*record, nil)
		defer rec.Close()
		bus.AddSink(rec)
		slog.Info("recording cassette", "path", *record)
	}
	proc := pipeline.NewProcessor(cfg, a.st, a.llm, a.emb, bus, a.ds)
	templates, err := a.st.Templates(ctx)
	if err != nil {
		return fmt.Errorf("load day template: %w", err)
	}
	if len(templates) == 0 {
		slog.Warn("day template is empty: run `linka seed` first (background calls will not appear)")
	}
	hero := &scenario.Hero{Cfg: cfg, DS: a.ds, Bus: bus, Proc: proc, Store: a.st, ASR: a.asr, LLM: a.llm}
	hero.Precut(ctx)
	runner := &scenario.Runner{DS: a.ds, Bus: bus, Proc: proc, Store: a.st, Hero: hero, Templates: templates}
	if _, err := runner.Reset(ctx); err != nil {
		return fmt.Errorf("initial run: %w", err)
	}
	gpu := &api.GPUSampler{URL: cfg.DCGMURL, Bus: bus}
	go gpu.Run(ctx, 2*time.Second)

	srv := &api.Server{Cfg: cfg, DS: a.ds, Bus: bus, Store: a.st, Proc: proc, Runner: runner,
		RAG: &rag.Service{Store: a.st, LLM: a.llm, Emb: a.emb, Run: bus.Run}, LLM: a.llm, Emb: a.emb, ASR: a.asr, GPU: gpu}
	if webui.Present() {
		srv.Web = webui.FS()
	} else {
		slog.Warn("no embedded web build; API only")
	}
	if cfg.DirectorKey == "" {
		slog.Warn("director key not set; director endpoints accept loopback clients only", "env", cfg.Director.KeyEnv)
	}
	hs := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	slog.Info("linka serve", "listen", cfg.Listen, "run", bus.Run(), "templates", len(templates), "day_calls", len(a.ds.Day))
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
