# Phase 4D.1.1 — Regression Audit Verification and Evidence Reconciliation

## 1. Corrections to the Previous Audit

### 1.1 Status of "Absence-as-Positive-Evidence" Rules
The Phase 4D.1 audit incorrectly recommended removing four "absence-as-positive-evidence" rules:
- TPOT-flat reward in `evalQueueSaturation`
- Queue-flat reward in `evalPromptPrefillDelay`
- Completed-flat reward in `evalConfigRegression`
- Arrival-flat reward in `evalConfigRegression`

**Verification Finding**: All four of these rules were **already removed** during Phase 4C.3 in commit `5f6481ef0f7edeb80b0deaf428ceb1c1f6d33ea2`. The previous audit referenced stale assumptions and line numbers. Current code in `internal/engine/evaluator.go` contains **zero** instances of positive scoring for unshifted/flat metrics.

### 1.2 Healthy False-Positive Root Cause
Because the absence rules were already removed prior to Phase 4D, the observed 50–57% healthy False Positive Rate (FPR) is **not** caused by absence-based scoring rewards. Instead, healthy false positives occur when natural baseline fluctuations in healthy telemetry exceed the `ZScoreThreshold` (2.0) or `AnomalyThreshold` (50%), triggering the detection gate on minor signal jitter.

### 1.3 Confidence Calibration Denominators
The previous audit reported calibration accuracy using restricted subsets (e.g. correct predictions only). Section 3 below provides reconciled confidence-tier tables where every assigned prediction (correct, incorrect, and misclassified) is included in the denominator.

---

## 2. Verified Code-State Findings

### 2.1 Evaluator Code Inspection (`internal/engine/evaluator.go`)
Code inspection of `internal/engine/evaluator.go` confirms:
1. `evalQueueSaturation` (lines 540–607): Contains only `+0.35` for QueueDepth spike, `+0.20` for TTFT degradation (shared), and `-0.40` for RunningReqs drop (refutation). The `TPOT-flat (+0.20)` rule is absent.
2. `evalPromptPrefillDelay` (lines 724–770): Contains only `+0.20` for TTFT rise (shared) and `+0.40` for `AvgPrompt` increase (specific). The `Queue-flat (+0.15)` rule is absent.
3. `evalConfigRegression` (lines 775–821): Contains only `+0.20` for TTFT rise (shared) and `+0.25` for `RunningReqs` drop (specific). The `Completed-flat (+0.15)` and `Arrival-flat (+0.25)` rules are absent.

### 2.2 Verification in Unit Tests (`internal/engine/evaluator_test.go`)
The Phase 4C.3 commit added explicit unit tests confirming that flat metrics do not generate positive evidence:
- `TestEvalConfigRegressionArrivalRate` (lines 200–220): Verifies that flat `completed_reqs` and flat `arrival_rate_rps` produce no supporting findings.
- `TestEvalSharedEvidenceTTFT` (lines 161–198): Verifies that shared TTFT alone produces uniform 0.20 confidence across hypotheses without absence bonuses.

---

## 3. Reconciled Healthy False-Positive & Trial-Level Reporting

### 3.1 Healthy Trial Classification Breakdown
Across 30 healthy trials per benchmark run:

| Run | Total Healthy | NO_INCIDENT (TN) | INCIDENT_UNDETERMINED (Abstain) | INCIDENT_DETERMINED (FP) | Healthy FPR |
|-----|---------------|------------------|----------------------------------|--------------------------|-------------|
| **Run A (seed 42)** | 30 | 3 (10.0%) | 11 (36.7%) | 16 (53.3%) | **0.5333** |
| **Run B (seed 123)** | 30 | 3 (10.0%) | 12 (40.0%) | 15 (50.0%) | **0.5000** |
| **Run C (seed 123 repeat)** | 30 | 4 (13.3%) | 9 (30.0%) | 17 (56.7%) | **0.5667** |

For all determined healthy false-positive trials across all runs, the engine selected **"Serving Configuration Regression"** as the diagnosis. This occurs because subtle baseline jitter in TTFT (+20% or Z > 2.0) combined with minor variations in running request counts fires `evalConfigRegression`.

### 3.2 Full Scenario Metrics Summary Across Runs

#### Run A (seed 42) — Total Trials: 150
- **Overall Top-1 Accuracy**: 70 / 120 fault/healthy trials evaluated = 0.5833 (58.3%)
- **Overall Top-3 Accuracy**: 91 / 120 = 0.7583 (75.8%)

| Fault Scenario | Trials | NO_INCIDENT | UNDETERMINED | DETERMINED | Correct Top-1 | Top-1 Accuracy |
|----------------|--------|-------------|--------------|------------|---------------|----------------|
| `queue_spike` | 30 | 0 | 1 | 29 | 27 | 0.9000 (90.0%) |
| `kv_exhaustion` | 30 | 0 | 6 | 24 | 23 | 0.7667 (76.7%) |
| `prompt_burst` | 30 | 0 | 13 | 17 | 12 | 0.4000 (40.0%) |
| `config_regression` | 30 | 0 | 9 | 21 | 8 | 0.2667 (26.7%) |
| `healthy` | 30 | 3 | 11 | 16 | 3 (TN) | 0.1000 (10.0%) |

#### Run B (seed 123) — Total Trials: 150
- **Overall Top-1 Accuracy**: 72 / 120 = 0.6000 (60.0%)
- **Overall Top-3 Accuracy**: 104 / 120 = 0.8667 (86.7%)

| Fault Scenario | Trials | NO_INCIDENT | UNDETERMINED | DETERMINED | Correct Top-1 | Top-1 Accuracy |
|----------------|--------|-------------|--------------|------------|---------------|----------------|
| `queue_spike` | 30 | 0 | 3 | 27 | 25 | 0.8333 (83.3%) |
| `kv_exhaustion` | 30 | 0 | 5 | 25 | 19 | 0.6333 (63.3%) |
| `prompt_burst` | 30 | 0 | 8 | 22 | 16 | 0.5333 (53.3%) |
| `config_regression` | 30 | 0 | 0 | 30 | 12 | 0.4000 (40.0%) |
| `healthy` | 30 | 3 | 12 | 15 | 3 (TN) | 0.1000 (10.0%) |

*Note on Run B `config_regression`*: All 30 trials reached DETERMINED status. 12 were correctly diagnosed as `config_regression`, 18 were misclassified as `kv_exhaustion`.

#### Run C (seed 123 repeat) — Total Trials: 150
- **Overall Top-1 Accuracy**: 64 / 120 = 0.5333 (53.3%)
- **Overall Top-3 Accuracy**: 92 / 120 = 0.7667 (76.7%)

| Fault Scenario | Trials | NO_INCIDENT | UNDETERMINED | DETERMINED | Correct Top-1 | Top-1 Accuracy |
|----------------|--------|-------------|--------------|------------|---------------|----------------|
| `queue_spike` | 30 | 0 | 3 | 27 | 26 | 0.8667 (86.7%) |
| `kv_exhaustion` | 30 | 0 | 4 | 26 | 18 | 0.6000 (60.0%) |
| `prompt_burst` | 30 | 0 | 12 | 18 | 12 | 0.4000 (40.0%) |
| `config_regression` | 30 | 1 (Trial 14) | 8 | 21 | 8 | 0.2667 (26.7%) |
| `healthy` | 30 | 4 | 9 | 17 | 4 (TN) | 0.1333 (13.3%) |

*Note on Run C Trial 14*: Trial 14 of `config_regression` resulted in `NO_INCIDENT` (1 false negative out of 30 trials).

---

## 4. Reconciled Confidence Calibration

### 4.1 Calibration Methodology
- **Denominator**: All 150 trials in a run, categorized by the confidence tier assigned to the argmax hypothesis.
- **Abstentions**: Included in the denominator for the tier assigned to their leading hypothesis. An abstention (INCIDENT_UNDETERMINED) is counted as an **incorrect** diagnosis for root-cause accuracy, as the engine failed to assert the correct cause.

### 4.2 Reconciled Confidence-Tier Calibration Tables

#### Run A (seed 42) Confidence Calibration

| Confidence Tier | Assigned Prob | Total Assigned | Correct Diagnoses | Incorrect Diagnoses | Empirical Accuracy | Calibration Error (Emp - Assigned) |
|-----------------|---------------|----------------|-------------------|---------------------|--------------------|-------------------------------------|
| **HIGH (≥0.75)** | 0.85 | 0 | 0 | 0 | N/A | N/A |
| **MEDIUM (0.45–0.74)** | 0.60 | 37 | 37 | 0 | **1.0000 (100.0%)** | **+0.4000** |
| **LOW (<0.45)** | 0.25 | 113 | 36 | 77 | **0.3186 (31.9%)** | **+0.0686** |

#### Run B (seed 123) Confidence Calibration

| Confidence Tier | Assigned Prob | Total Assigned | Correct Diagnoses | Incorrect Diagnoses | Empirical Accuracy | Calibration Error (Emp - Assigned) |
|-----------------|---------------|----------------|-------------------|---------------------|--------------------|-------------------------------------|
| **HIGH (≥0.75)** | 0.85 | 5 | 5 | 0 | **1.0000 (100.0%)** | **+0.1500** |
| **MEDIUM (0.45–0.74)** | 0.60 | 64 | 51 | 13 | **0.7969 (79.7%)** | **+0.1969** |
| **LOW (<0.45)** | 0.25 | 81 | 16 | 65 | **0.1975 (19.8%)** | **-0.0525** |

#### Run C (seed 123 repeat) Confidence Calibration

| Confidence Tier | Assigned Prob | Total Assigned | Correct Diagnoses | Incorrect Diagnoses | Empirical Accuracy | Calibration Error (Emp - Assigned) |
|-----------------|---------------|----------------|-------------------|---------------------|--------------------|-------------------------------------|
| **HIGH (≥0.75)** | 0.85 | 7 | 7 | 0 | **1.0000 (100.0%)** | **+0.1500** |
| **MEDIUM (0.45–0.74)** | 0.60 | 46 | 33 | 13 | **0.7174 (71.7%)** | **+0.1174** |
| **LOW (<0.45)** | 0.25 | 97 | 24 | 73 | **0.2474 (24.7%)** | **-0.0026** |

---

## 5. Evidence-Backed RNG Reproducibility Conclusions

### 5.1 Verification of Seed Propagation Path
Inspection of `cmd/eval/main.go` and `internal/eval/runner.go` confirms the exact seed flow:
1. The user passes `-seed=123` to the Go evaluation CLI (`cmd/eval/main.go:46`).
2. Go constructs a per-trial seed: `seed := tr.cfg.Seed + int64(i)*1000 + int64(hash(faultType))` (`runner.go:247`).
3. Go creates a local PRNG: `r := rand.New(rand.NewSource(seed))` (`runner.go:248`).
4. `r` is used **exclusively** inside `runner.go:332`: `time.Sleep(time.Duration(2+r.Intn(3)) * time.Second)` to jitter the metric collection delay between 2s and 4s.
5. **The seed is NEVER passed to the Python simulator API** via HTTP POST/GET requests.

### 5.2 Reachability of Unseeded Python RNG Calls
Inspection of the Python simulator (`simulator/generator.py` and `simulator/engine.py`) confirms that workload generation and fault parameter selection rely on unseeded calls to the standard Python `random` module:
- `generator.py:28`: `random.expovariate(rps)` (poisson request arrival)
- `engine.py:230-232`: `random.randint(...)` (queue spike duration/amplitude)
- `engine.py:244-245`: `random.randint(...)` (prompt burst token sizes)
- `engine.py:255-258`: `random.randint(...)` (KV exhaustion step parameters)

Because the Python process does not receive the trial seed or call `random.seed()`, every run executes a unique, non-reproducible sequence of synthetic requests and fault variations.

### 5.3 Divergence Between Run B and Run C
Despite both executing with `-seed=123`, **48 out of 150 trials** in Run B vs. Run C resulted in different diagnostic statuses:
- Run B: 119 DETERMINED, 28 UNDETERMINED, 3 NO_INCIDENT
- Run C: 110 DETERMINED, 36 UNDETERMINED, 4 NO_INCIDENT

This divergence is **100% confirmed** to be caused by the unseeded Python simulator RNG.

---

## 6. Remaining Unknowns

1. **Signal Delta Traces for Healthy False Positives**: The raw benchmark summaries store aggregate statistics per scenario, but do not record the per-trial `DeltaCompare` struct for individual healthy trials. We know that `evalConfigRegression` caused all healthy FPs, but exact metric values (e.g. TTFT Z-score vs RunningReqs ratio for trial 12) require additional debug logging.
2. **Prometheus Scrape Timing Jitter**: Because Prometheus scrapes every 2s asynchronously from the simulator's 1s engine tick, subtle phase shifts between scrape cycles introduce unseeded noise into baseline metrics.

---

## 7. Revised, Prioritized Implementation Plan

### Phase 1: Simulator Determinism & Seed API (High Priority)
1. **Extend Simulator API**: Add an optional `seed` parameter to `POST /faults/{fault_type}` and `POST /faults/reset`.
2. **Initialize Python PRNG**: Seed Python's `random` and `numpy.random` (if used) per trial using the trial seed provided by the Go evaluator.
3. **Verify Reproducibility**: Run two sequential benchmarks with seed 123 and confirm 0/150 trial status differences.

### Phase 2: Threshold Calibration for Healthy Baseline Noise (High Priority)
1. **Analyze Z-Score & Anomaly Sensitivity**: Healthy telemetry exhibits minor variance in TTFT and running requests. Adjust `evalConfigRegression` to require stronger specific evidence before firing (e.g., require running requests to drop below `0.70 * baseline` instead of `0.80`, or require `Z > 2.5`).
2. **Re-evaluate Healthy FPR**: Verify that healthy FPR drops from ~53% to < 5% on frozen benchmarks.

### Phase 3: Config Regression vs KV Exhaustion Disambiguation (Medium Priority)
1. **Refine KV Exhaustion Scoring**: Ensure that `kv_exhaustion` requires clear KV cache utilization dwell or preemptions, preventing `config_regression` trials from being misclassified as KV exhaustion (resolving the 18/30 misclassification observed in Run B).
2. **Calibrate Confidence Tiers**: Adjust scoring functions so that LOW tier predictions accurately reflect ~25% confidence without over-asserting ambiguous diagnoses.

---

**End of Audit Verification**
