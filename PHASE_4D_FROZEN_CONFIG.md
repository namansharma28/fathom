# Phase 4D — Frozen Benchmark Configuration & Provenance Record

Recorded at start of Phase 4D execution. This is the frozen configuration for runs A/B/C.
Do not substitute values from memory; every value below has an artifact source.

## Repository identity (recorded live)

- Branch: `main`
- HEAD commit: `9b6afe61a6d826d607eb979de067b54a5cbd598f` ("Refactor mkTrial function to include DiagnosisStatus and update tests")
- Uncommitted changes present (from Phase 4C.3, retained untouched):
  - Modified: `internal/collector/collect_test.go`, `internal/collector/signals.go`, `internal/engine/evaluator.go`, `internal/engine/investigation.go`, `internal/engine/stats_test.go`
  - Untracked: `assets/`, `docs/INVESTOR_PITCH.md`, `docs/PATENT_STRATEGY.md`, `internal/engine/evaluator_test.go`, `requirements.txt` (root — created via `cp simulator/requirements.txt .` for the Docker build context; purpose established, retained), `simulator/requirements-dev.txt` (dev-only: `-r requirements.txt` + `pytest`)
- **The 4D backend is built from this working tree, which includes the uncommitted 4C.3 fixes. The Phase 4C.2 reference artifacts predate those fixes.**

## Untracked root `requirements.txt` status

- Tracked: **No** (untracked, in git status).
- Purpose: Docker build context copy of `simulator/requirements.txt` (simulator `Dockerfile` copies `requirements.txt` from the repo root context; the compose file builds with context `./simulator`).
- Disposition: **Retained** — required by the Docker build; do not delete.

## Frozen configuration (recovered from artifacts, not memory)

| Setting | Frozen value | Source |
|---|---|---|
| Scenario set | `core` = queue_spike, kv_exhaustion, config_regression, prompt_burst | `internal/eval/runner.go` `scenarioPresets` |
| Fault trials per scenario | 30 | `DefaultConfig().TrialsPerScenario`; run scripts pass `-trials=30` |
| Healthy trials | 30 | `DefaultConfig().HealthyTrials`; run scripts pass `-healthy=30` |
| Total trials | 150 | 4×30 + 30; confirmed `total_trials: 150` in both 4C.2 summaries |
| Seed (run A) | 42 | `run_eval_a.sh` |
| Seed (run B) | 123 | `run_eval_b.sh` |
| Seed (run C) | 123 | Phase 4D spec: "Repeat core benchmark, seed 123" — **no existing script; executed fresh** (run_eval_c.sh is the holdout/seed-456 run, not this run) |
| Per-trial seed derivation | `cfg.Seed + i*1000 + hash(faultType)` (31-multiplier char hash) | `internal/eval/runner.go` `runScenarioTrials` |
| Investigation window | 2m | `DefaultConfig()`; not overridden by run scripts |
| Baseline window | 2m | `DefaultConfig()`; not overridden by run scripts |
| Anomaly threshold | 50.0 | `DefaultConfig()`; not overridden by run scripts |
| Manifest settle wait | 2s + R.Intn(3)s | `runner.go` `runSingleTrial` |
| Fault-clear reset + settle | `POST /faults/reset` + 500ms | `runner.go` |
| Simulator version | 0.1.0 | 4C.2 summaries (`simulator_version`); to re-verify against fresh image |
| Ground truth | `GET /eval/status` only; never Prometheus or diagnosis inputs | `runner.go` assertions (4C.1) |

## Exact 4D execution commands (from run scripts)

```
# Run A
cd /home/nmn/Projects/ecosys_grafene/fathom
go run ./cmd/eval -trials=30 -healthy=30 -seed=42 -scenarios=core -out=eval_run_a_core

# Run B
go run ./cmd/eval -trials=30 -healthy=30 -seed=123 -scenarios=core -out=eval_run_b_core

# Run C (repeat of B; no script exists — exact command above, seed 123, new output dir)
go run ./cmd/eval -trials=30 -healthy=30 -seed=123 -scenarios=core -out=eval_run_c_core_repeat
```

4D uses new output directories (`eval_4d_*`) so existing 4B/4C dirs are not overwritten.

## Provenance of earlier reference runs (verified from trials.csv seeds + summaries)

| Run | Dir | Seed recorded in trials.csv | Timestamp | Notes |
|---|---|---|---|---|
| Phase 4B #1 | `eval_run_a_core` | 95284840984 (time-based) | 2026-12-18 19:53:26 | Pre-4C engine; FPR_healthy=1.0, no healthy abstention |
| Phase 4B #2 | `eval_run_b_core` | −4874961842512166372 (time-based) | 2026-12-18 22:17:40 | Pre-4C engine; FPR_healthy=1.0 |
| Phase 4C.2 #1 | `eval_run_4c2_core` | 95800885659548627 (time-based) | 2026-12-19 21:43:02 | Post-4C.2 engine; FPR_healthy=0, healthy abstention 6/30 |
| Phase 4C.2 #2 | `eval_run_4c2_core_repeat` | 95284840984 (time-based) | 2026-12-19 22:03:31 | Post-4C.2 engine; healthy abstention 5/30 |

### Discrepancy recorded (per "do not guess; report missing information")

1. **The "Core seed 42 / seed 123" frozen settings come from `run_eval_a.sh` / `run_eval_b.sh` and the Phase 4D spec — NOT from the 4C.2 reference artifacts.** All four earlier runs recorded time-based seeds (negative/positive int64 nanosecond values), so they were executed without the `-seed` flag. No artifact claims 4C.2 used seeds 42/123.
2. **No existing script corresponds to "repeat core, seed 123".** `run_eval_c.sh` runs the holdout scenarios (combined_kv_queue, partial_kv_preemption) at seed 456 with `-healthy=0` — a different workload. Run C in Phase 4D is therefore a fresh execution of the run-B command with a new output directory.
3. **Measurement artifact in 4B summaries:** `mean_detection_delay_ms` values (~3.0e9) are off by 1000× vs the per-trial `trials.csv` values (~2–4s in ms); 4B summaries mislabeled the unit (values are actually ns-scale). 4C.2/4D harness reports the delay in correct ms. This is a measurement inconsistency to note when comparing 4B vs 4C.2/4D, not a 4D defect.
4. **Engine delta:** 4B runs used the pre-4C engine; 4C.2 used the post-4C.2 engine; 4D will use the working tree including the uncommitted 4C.3 fixes (signal catalogue, family classification, removal of absence-as-positive-evidence rules, Sprintf bug fix). Comparisons in Section 5E must attribute metric changes to these engine deltas, not to seed or methodology.

## Disposition

All settings required by the Phase 4D spec are established from artifacts. Nothing missing. Proceed to Section 2 (environment preparation).
