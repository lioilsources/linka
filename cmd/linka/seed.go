package main

import (
	"context"
	"flag"

	"linka/internal/pipeline"
	"linka/internal/seed"
)

func cmdSeed(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	cf := addCommon(fs)
	opt := seed.Options{}
	fs.IntVar(&opt.Limit, "limit", 0, "max seed calls (0 = all)")
	fs.IntVar(&opt.Workers, "workers", 16, "concurrent call pipelines")
	fs.BoolVar(&opt.ForceKB, "force-kb", false, "re-embed KB articles")
	fs.BoolVar(&opt.ForceTemplates, "force-templates", false, "recompute the day template")
	fs.BoolVar(&opt.SkipDay, "skip-day", false, "skip the day template")
	jsonObject := fs.Bool("json-object", false, "batch analysis with json_object + validation instead of json_schema")
	fs.Parse(args)
	a, err := newApp(ctx, cf, true)
	if err != nil {
		return err
	}
	defer a.close()
	opt.ReportDir = a.cfg.ReportDir
	proc := pipeline.NewProcessor(a.cfg, a.st, a.llm, a.emb, nil, a.ds)
	proc.BatchJSONObject = *jsonObject
	return (&seed.Seeder{DS: a.ds, Store: a.st, Proc: proc, Emb: a.emb, Opt: opt}).Run(ctx)
}
