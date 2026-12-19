// Fathom evaluation harness entrypoint.
//
// Runs the simulation-based diagnostic reliability evaluation against the
// simulator + Prometheus + Fathom API, and writes JSON / CSV / Markdown
// reports plus a resource-benchmark CSV into the output directory.
//
// All results are SIMULATION-BASED and are labeled as such in the reports.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/grafene/fathom/internal/eval"
)

// scenarioPresets groups fault types so a single flag can select them.
var scenarioPresets = map[string]map[eval.FaultType]bool{
	"core": {
		eval.FaultQueueSpike:       true,
		eval.FaultKVExhaustion:     true,
		eval.FaultConfigRegression: true,
		eval.FaultPromptBurst:      true,
	},
	"holdout": {
		eval.FaultHoldoutCombined: true,
		eval.FaultHoldoutPartial:  true,
	},
}

func main() {
	cfg := eval.DefaultConfig()

	var scenarioSel string
	flag.IntVar(&cfg.TrialsPerScenario, "trials", cfg.TrialsPerScenario, "fault trials per scenario")
	flag.IntVar(&cfg.HealthyTrials, "healthy", cfg.HealthyTrials, "healthy-operation trials (false-positive baseline)")
	flag.StringVar(&cfg.SimulatorURL, "simulator", cfg.SimulatorURL, "simulator base URL")
	flag.StringVar(&cfg.PrometheusURL, "prometheus", cfg.PrometheusURL, "Prometheus / Fathom base URL")
	flag.StringVar(&cfg.APIBaseURL, "api-base-url", cfg.APIBaseURL, "explicit Fathom API base URL (empty -> derive from -prometheus)")
	flag.StringVar(&cfg.OutputDir, "out", cfg.OutputDir, "output directory for reports")
	flag.Int64Var(&cfg.Seed, "seed", cfg.Seed, "random seed (-1 for time-based)")
	flag.DurationVar(&cfg.InvestigationWindow, "investigation-window", cfg.InvestigationWindow, "incident window for investigations")
	flag.DurationVar(&cfg.BaselineWindow, "baseline-window", cfg.BaselineWindow, "baseline window for investigations")
	flag.Float64Var(&cfg.AnomalyThreshold, "anomaly-threshold", cfg.AnomalyThreshold, "anomaly threshold (% mean deviation)")
	flag.StringVar(&scenarioSel, "scenarios", "core", "scenario preset(s): core, holdout, all, or a comma-separated list of fault types")
	flag.BoolVar(&cfg.AllowMissingFaultID, "allow-missing-fault-id", cfg.AllowMissingFaultID, "legacy compat: accept an injection response without fault_id (type-only ground-truth check)")
	flag.Parse()

	// Resolve scenario selection.
	cfg.Scenarios = resolveScenarios(scenarioSel)

	if cfg.Seed < 0 {
		cfg.Seed = time.Now().UnixNano()
	}

	log.Printf("Fathom evaluation harness starting")
	log.Printf("  simulator:     %s", cfg.SimulatorURL)
	log.Printf("  prometheus:    %s", cfg.PrometheusURL)
	log.Printf("  scenarios:     %v (%d fault trials each)", cfg.Scenarios, cfg.TrialsPerScenario)
	log.Printf("  healthy trials: %d", cfg.HealthyTrials)
	log.Printf("  output dir:    %s", cfg.OutputDir)
	log.Printf("  NOTE: results are SIMULATION-BASED and do not validate real GPU / live vLLM.")

	tr, err := eval.NewTrialRunner(cfg)
	if err != nil {
		log.Fatalf("failed to build trial runner: %v", err)
	}

	ctx := context.Background()
	summary, err := tr.RunEvaluation(ctx)
	if err != nil {
		log.Fatalf("evaluation failed: %v", err)
	}

	// Write outputs.
	if err := writeAll(tr, summary, cfg.OutputDir); err != nil {
		log.Fatalf("failed to write reports: %v", err)
	}

	log.Printf("evaluation complete: %d trials, reports written to %s", summary.TotalTrials, cfg.OutputDir)
}

// resolveScenarios turns a preset flag value into an ordered scenario list.
func resolveScenarios(sel string) []eval.FaultType {
	seen := map[eval.FaultType]bool{}
	var out []eval.FaultType
	add := func(ft eval.FaultType) {
		if !seen[ft] {
			seen[ft] = true
			out = append(out, ft)
		}
	}

	parts := strings.Split(sel, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch p {
		case "":
			// ignore
		case "all":
			add(eval.FaultQueueSpike)
			add(eval.FaultKVExhaustion)
			add(eval.FaultConfigRegression)
			add(eval.FaultPromptBurst)
			add(eval.FaultHoldoutCombined)
			add(eval.FaultHoldoutPartial)
		case "core", "holdout":
			for ft := range scenarioPresets[p] {
				add(ft)
			}
		default:
			// Direct fault-type name(s).
			add(eval.FaultType(p))
		}
	}

	// Preserve a stable, documented order regardless of map iteration.
	order := []eval.FaultType{
		eval.FaultQueueSpike,
		eval.FaultKVExhaustion,
		eval.FaultConfigRegression,
		eval.FaultPromptBurst,
		eval.FaultHoldoutCombined,
		eval.FaultHoldoutPartial,
	}
	var ordered []eval.FaultType
	for _, ft := range order {
		if seen[ft] {
			ordered = append(ordered, ft)
		}
	}
	// Append any unrecognized names at the end so nothing is silently dropped.
	for ft := range seen {
		ordered = append(ordered, ft)
	}
	// De-dup while preserving first-seen order.
	final := map[eval.FaultType]bool{}
	var res []eval.FaultType
	for _, ft := range ordered {
		if !final[ft] {
			final[ft] = true
			res = append(res, ft)
		}
	}
	if len(res) == 0 {
		res = append(res, order...)
	}
	return res
}

// writeAll persists every report format.
func writeAll(tr *eval.TrialRunner, summary *eval.EvaluationSummary, outDir string) error {
	trials, benchmarks := tr.Export()

	jsonPath := filepath.Join(outDir, "evaluation_summary.json")
	csvPath := filepath.Join(outDir, "trials.csv")
	mdPath := filepath.Join(outDir, "report.md")
	resPath := filepath.Join(outDir, "resource_benchmarks.csv")

	if err := eval.WriteJSON(summary, jsonPath); err != nil {
		return fmt.Errorf("json: %w", err)
	}
	if err := eval.WriteCSV(trials, csvPath); err != nil {
		return fmt.Errorf("csv: %w", err)
	}
	if err := eval.WriteMarkdownReport(summary, mdPath); err != nil {
		return fmt.Errorf("markdown: %w", err)
	}
	if err := eval.WriteResourceBenchmarks(benchmarks, resPath); err != nil {
		return fmt.Errorf("resource benchmarks: %w", err)
	}

	log.Printf("wrote: %s", jsonPath)
	log.Printf("wrote: %s", csvPath)
	log.Printf("wrote: %s", mdPath)
	log.Printf("wrote: %s", resPath)
	return nil
}
