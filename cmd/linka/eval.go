package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"linka/internal/evalx"
)

func cmdEval(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "hints" && args[0] != "clusters") {
		return errors.New("usage: linka eval hints|clusters [flags]")
	}
	what := args[0]
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	cf := addCommon(fs)
	fs.Parse(args[1:])
	a, err := newApp(ctx, cf, true)
	if err != nil {
		return err
	}
	defer a.close()
	ev := &evalx.Evaluator{DS: a.ds, Store: a.st, Emb: a.emb, ReportDir: a.cfg.ReportDir}
	if what == "hints" {
		rep, err := ev.Hints(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("eval hints: %d queries, %d with expected solution\n", rep.N, rep.Expected)
		fmt.Println("  tau   shown correct precision coverage false_on_null")
		for _, t := range rep.Thresholds {
			if int(t.Tau*100+0.5)%5 == 0 || (rep.ChosenTau != nil && t.Tau == *rep.ChosenTau) {
				fmt.Printf("  %.2f  %5d %7d %9.3f %8.3f %d\n", t.Tau, t.Shown, t.Correct, t.Precision, t.Coverage, t.FalseOnNull)
			}
		}
		if rep.ChosenTau != nil {
			fmt.Printf("\nProposal for deploy/linka.yaml:\nassist:\n  tau_show: %.2f   # linka eval hints, %s\n", *rep.ChosenTau, rep.MeasuredAt)
		} else {
			fmt.Println("\nNo threshold reaches precision 0.9; keep tau_show and inspect report/hints_eval.json.")
		}
		fmt.Printf("report: %s/hints_eval.json\n", a.cfg.ReportDir)
		return nil
	}
	rep, err := ev.Clusters(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("eval clusters: %d day calls\n", rep.N)
	fmt.Println("  tau   prec  recall  f1     clusters A_share A_purity A_new")
	for _, s := range rep.Stats {
		fmt.Printf("  %.2f  %.3f %.3f  %.3f  %4d     %.3f   %.3f    %v\n", s.Tau, s.PairPrecision, s.PairRecall, s.F1, s.Clusters, s.IncidentShare, s.IncidentPurity, s.IncidentNew)
	}
	if rep.ChosenTau != nil {
		fmt.Printf("\nProposal for deploy/linka.yaml:\ncluster:\n  tau_cluster: %.2f   # linka eval clusters, %s\n", *rep.ChosenTau, rep.MeasuredAt)
	} else {
		fmt.Println("\nNo threshold separates incident A; inspect report/clusters_eval.json.")
	}
	return nil
}
