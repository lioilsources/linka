package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"

	"linka/internal/evalx"
	"linka/internal/pipeline"
)

func cmdBench(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	cf := addCommon(fs)
	n := fs.Int("n", 128, "seed calls to process")
	conc := fs.Int("concurrency", 16, "concurrent call pipelines")
	noASR := fs.Bool("no-asr", false, "skip the ASR throughput part")
	fs.Parse(args)
	a, err := newApp(ctx, cf, true)
	if err != nil {
		return err
	}
	defer a.close()
	if *conc > a.llm.Sem.Cap() {
		a.llm.Sem.SetCap(*conc)
	}
	proc := pipeline.NewProcessor(a.cfg, a.st, a.llm, a.emb, nil, a.ds)
	ev := &evalx.Evaluator{DS: a.ds, Store: a.st, Emb: a.emb, ReportDir: a.cfg.ReportDir}
	asrc := a.asr
	if *noASR {
		asrc = nil
	}
	rep, err := ev.Bench(ctx, proc, asrc, *n, *conc)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(b))
	fmt.Printf("report: %s/bench.json\n", a.cfg.ReportDir)
	return nil
}
