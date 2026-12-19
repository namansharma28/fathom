# Phase 4C Design Audit: Diagnostic Validity

> **Status:** Design review only — **no implementation has been performed.** No files edited,
> no thresholds changed, nothing committed. Holdout results are cited only as evidence of
> *structural* failure modes; every proposed mechanism is justified from code structure and
> core-run behavior, and any numeric criterion is a starting point to be validated on
> **core scenarios first**, never fitted to holdout outcomes.
>
> **Companion evidence:** the Phase 4B simulation benchmark report (Runs A/B core, C1/C2
> holdout; 30 trials each) was delivered separately in chat. Key benchmark findings this
> audit explains: healthy FPR 100% on both seeds; evaluator always selects one of four
> concrete hypotheses (no all-clear); queue saturation & config regression 100% Top-1;
> KV exhaustion ~23–30% Top-1; Large Prompt Prefill Delay 0% Top-1; combined KV+queue
> holdout → Queue in 30/30; partial KV preemption correct only 4/30; all trials completed.

---

## A. Healthy / All-Clear Decision

### A.1 Where the decision currently happens (full trace)

1. **Collection** — `internal/engine/investigation.go:63` `Investigate` computes baseline
   `[start−windowDur, start]` and incident `[start, start+windowDur]`, then collects 10
   signals (`internal/collector/signals.go:13-23`) — histogram-first for TTFT/TPOT with a
   joint both-windows decision (`internal/engine/investigation.go:112-136`), gauge
   fallback otherwise (`:138-161`).
2. **Comparison** — deltas are built in the loop at
   `internal/engine/investigation.go:164-187` via `CompareWindows`
   (`internal/engine/stats.go:225-270`), producing per-signal `PctChangeMean`,
   `PctChangeP95`, `ZScore` (only when baseline `StdDev > 1e-9`,
   `internal/engine/stats.go:247-250`), and `SaturationDwell`.
3. **The decision point** — `internal/engine/investigation.go:193`:
   `diagnosis := inv.evaluator.Evaluate(deltas)`. This is the single place an all-clear
   *could* exist, and it does not.
4. **Selection** — `internal/engine/evaluator.go:63-95`: four hypotheses are always
   constructed, then `best := hypotheses[0]; if h.Confidence > best.Confidence { best = h }`
   (strict `>`, `internal/engine/evaluator.go:72-77`). **There is no branch that returns
   "No Incident."** Ties go to the queue hypothesis purely by declaration order.

The ironic detail: `buildSummary` already contains a no-findings string — *"No significant
signal deviation detected above threshold; telemetry appears within baseline bounds"*
(`internal/engine/evaluator.go:385`) — but it is attached to a `Diagnosis` whose
`LikelyCause` still names a concrete fault. The language for healthy operation exists; the
verdict does not.

### A.2 Why healthy trials FPR = 100%

`CalculateScenarioMetrics` (`internal/eval/types.go:249-255`) counts any non-`"No Incident"`
prediction as FP. Since `Evaluate` always names a concrete cause, **every healthy trial is
structurally an FP** regardless of telemetry. The scoring math makes it worse in
presentation: on healthy gauge jitter, TTFT P95 fluctuations routinely clear the +0.35
TTFT rule (`internal/engine/evaluator.go:129-140`), giving queue 0.35–0.55 →
confidenceLabel ≥0.45 → **MEDIUM/HIGH-confidence "Queue Saturation" on a healthy cluster**
(`confidenceLabel`, `internal/engine/evaluator.go:448-457`).

### A.3 What all-clear evidence is already available

Each `DeltaCompare` already carries everything needed for a principled gate:

| Signal | Gate-usable statistic | Caveat |
|---|---|---|
| queue_depth, running_requests, kv_cache_usage, GPU gauges | `ZScore` (real StdDev from raw observations) + `PctChangeMean` | Z nil when baseline variance ~0 |
| completed, preemptions (counters) | `PctChangeMean` (rate deltas) | Pct=100 when baseline 0 (`internal/engine/stats.go:236-245`) — mostly benign |
| ttft_p95, tpot_p95 (histogram path) | `PctChangeP95` | **StdDev is nil on the histogram path** (`internal/engine/stats.go:176`), so Z is always nil there (`internal/engine/stats.go:247-250`) |

And the config's own declared semantics support a global gate: `AnomalyThreshold` is
documented as *"% deviation vs baseline considered anomalous"*
(`internal/config/config.go:27`, default 50.0 at `internal/config/config.go:41`) but is
currently only consumed piecemeal inside individual rules
(`internal/engine/evaluator.go:115, 129, 143, 239, 284, 298, 330`) — never as a
*detection* gate.

### A.4 Proposed decision mechanism — two stages

**Stage 1 — Global anomaly gate (detection).** Before hypothesis scoring, compute
per-signal significance:

- Use `ZScore` when available (raw-gauge signals): significant if `|Z| > 2` — Z is the
  statistically defensible criterion because healthy baseline StdDev is measured, not
  assumed.
- Fall back to `|PctChangeMean| > AnomalyThreshold` (the existing 50%) or
  `PctChangeP95 > AnomalyThreshold` when Z is nil (histogram TTFT/TPOT, zero-variance
  baselines).
- Counters (preemptions) need an absolute floor too (e.g., incident mean ≥ some minimum
  rate) so `Pct=100` on a tiny baseline doesn't count as significant.

If **no** signal is significant → return `Status = NO_INCIDENT`. This is the missing
branch; it kills the structural FP without touching any per-hypothesis weight.

**Stage 2 — Abstention margin (discrimination).** Even when Stage 1 fires, require the
winner to beat the runner-up by a margin (e.g., `best.Confidence − runnerUp.Confidence ≥ 0.10`,
illustrative). If not → `Status = INCIDENT_UNDETERMINED`, with `LikelyCause` empty and the
near-tied hypotheses surfaced as alternatives. This directly addresses the
combined/ambiguous failure mode without re-tuning any single hypothesis.

**Insufficient-evidence vs healthy** are distinct states: `NO_INCIDENT` (gate quiet —
healthy operation), `INCIDENT_UNDETERMINED` (gate fired but no hypothesis separates),
`INCIDENT_DETERMINED` (gate fired + margin met). Healthy trials should land almost
entirely in state 1; a healthy trial landing in state 2 is itself a diagnostic-quality
signal worth reporting.

### A.5 Trade-offs

- **Gate too tight → missed incidents.** A slowly developing fault may stay under Z>2 /
  pct>50 in a 10-min window. Mitigation: the gate is *detection-only*; a "borderline" band
  (e.g., any signal with `1.5 < |Z| ≤ 2` or `30% < pct ≤ 50%`) can map to
  `INCIDENT_UNDETERMINED` rather than silence — a deliberate third outcome instead of a
  binary risk swap. The exact band is a core-validation question, not a holdout-fitting
  question.
- **Z-based gate depends on baseline variance quality.** A frozen/flat baseline
  (StdDev≈0) makes any wiggle a huge Z — but `internal/engine/stats.go:247-250` already
  guards `> 1e-9`; still, near-zero StdDev needs the absolute-floor companion rule above.
- **Threshold reuse vs new config.** Reusing `AnomalyThreshold` for the pct fallback
  honors existing config semantics; the Z criterion and margin deserve their own config
  fields (`ZScoreThreshold`, `AbstentionMargin`) so they're independently tunable and
  documented.

---

## B. Hypothesis Discrimination

### B.1 Exact scoring mechanics (current)

| Hypothesis | Evidence rules | Weights | Cap | Realistic max |
|---|---|---|---|---|
| Queue Saturation (`internal/engine/evaluator.go:100-176`) | queue spike (Z>2 ∨ pctMean>50) +0.35; TTFT (pctP95>50 ∨ Z>2) +0.35; **TPOT flat** +0.20; running <0.8×baseline −0.40 | 0.35/0.35/0.20/−0.40 | 0.95 | **0.90** |
| KV Cache Exhaustion (`internal/engine/evaluator.go:181-267`) | cacheSaturated (mean>0.90 ∨ P95>0.95 ∨ dwell≥0.50) +0.30; preemptions ≥3× baseline +0.15; TPOT pctP95>50 +0.30; GPU-temp refutes only | 0.30/0.15/0.30 | 0.95 | **0.75** (only with cacheSaturated) |
| Prompt Prefill Delay (`internal/engine/evaluator.go:272-313`) | TTFT pctP95>50 +0.30; queue flat +0.15 | 0.30/0.15 | 0.90 | **0.45** |
| Config Regression (`internal/engine/evaluator.go:318-378`) | TTFT pctP95>50 +0.30; completed-rate flat +0.20; running <0.8× +0.20 | 0.30/0.20/0.20 | 0.85 | **0.70** |

Plus: strict-`>` best-of-4 with queue-first tie-break
(`internal/engine/evaluator.go:72-77`).

### B.2 Root cause 1 — shared TTFT evidence, unequal awards

TTFT P95 >50% is the workhorse signal for *three* hypotheses (queue +0.35, config +0.30,
prefill +0.30). But queue is the only one that can also collect TPOT-flat (+0.20, fires
almost always since TPOT mean rarely moves >50%), reaching **0.55 from evidence that is
not queue-specific**. Config reaches 0.50–0.70; prefill is capped at 0.45 by its own
structure. So on any TTFT-elevated trial — which is nearly all fault trials — queue starts
ahead or ties ahead. This is why Queue wins 30/30 on the combined holdout: the sustained
10-rps small-request surge produces strong queue-depth + TTFT deltas, while KV's specific
evidence (cacheSaturated) is diluted below its probes.

### B.3 Root cause 2 — KV's score is bimodal on a single probe

KV = 0.30 + 0.15 + 0.30 = 0.75 *only* when `cacheSaturated` fires
(`internal/engine/evaluator.go:198-216`); without it, KV tops out at **0.45** (preempt
0.15 + TPOT 0.30) — below queue's 0.55. So the entire KV-vs-queue contest reduces to one
threshold probe against a *time-diluted gauge*. In `combined_kv_queue`, mixed small+long
requests keep mean usage under 0.90 / P95 under 0.95 / dwell under 0.50 while the queue
signal screams → queue 0.55–0.90 beats KV 0.45. In `partial_kv_preemption`, the 10 long
contexts + 0.3 rps drip cross the probe only sometimes (4/30 Top-1) — the rest of the time
KV loses 0.45 vs 0.55 on shared TTFT evidence.

### B.4 Root cause 3 — prefill is structurally un-winnable

- Max effective 0.45 < queue's 0.55 floor on identical TTFT evidence.
- `prompt_burst` itself (8 × 6000–9000-token prompts ≈ 8 × ~440 blocks ≫ 2000 total KV
  blocks, `simulator/engine.py:242-247`) *also saturates KV*, handing KV the +0.30
  cacheSaturated → KV 0.75 crushes prefill 0.45. The prefill fault's ground truth is
  arguably ambiguous by construction, but the engine has no way to even *argue* for
  prefill because:
- **The discriminating metric is never collected.** The simulator exports
  `simulated:avg_prompt_tokens` (`simulator/engine.py:571`) and
  `simulated:request_arrival_rate_rps` (`simulator/engine.py:572`) — neither appears in
  the 10-key catalogue (`internal/collector/signals.go:13-23`). Without avg prompt tokens,
  "prefill delay" is unfalsifiable: there is zero evidence distinguishing "TTFT rose
  because prompts got longer" from "TTFT rose because the queue got deep."

### B.5 Root cause 4 — negative evidence ("flat") awards positive confidence

Queue's TPOT-flat +0.20, prefill's queue-flat +0.15, and config's completed-flat +0.20
(`internal/engine/evaluator.go:143-154, 298-309, 347-361`) score *absence* of a competing
symptom as *presence* of support. On healthy trials these flatness rules fire constantly,
manufacturing confidence from noise. Flatness is legitimately useful for *refuting the
competing hypothesis*, but awarding it as support inflates every hypothesis
simultaneously.

### B.6 Proposed redesign — specificity-weighted evidence + cross-refutation

Keep the deterministic rule engine (a stated design property —
`internal/engine/evaluator.go:1-6`) but restructure scoring:

1. **Classify each evidence rule as specific, shared, or refuting.**
   - *Specific* (awards full weight to exactly one hypothesis): queue-depth Z/pct →
     queue; cacheSaturated + preemption-rate → KV; **avg_prompt_tokens pct-change →
     prefill (new signal)**; running-requests collapse with flat arrival rate → config.
   - *Shared* (TTFT elevation, latency pain generally): either award a small universal
     "incident severity" component (feeds Stage 1 detection, not discrimination), or split
     its weight proportionally across hypotheses by their specific-evidence presence —
     never full weight to multiple.
   - *Flatness rules*: convert from support (+) to *refutation of the competing
     hypothesis* (−). E.g., prefill's "queue flat" should subtract from queue's score, not
     add to prefill's.
2. **Add the two missing signals** to `internal/collector/signals.go:13-23` and the
   investigation key list (`internal/engine/investigation.go:88-99`):
   `simulated:avg_prompt_tokens` (raw gauge) and `simulated:request_arrival_rate_rps`
   (raw gauge). Both are already scraped by the same Prometheus instance; the collector
   needs one more entry each. This single change makes prefill *diagnosable* and gives
   queue/config a genuinely specific discriminator (arrival-rate spike vs
   flat-arrival-with-collapsed-running).
3. **Soften KV's bimodality structurally, not by threshold-lowering.** Add partial-credit
   KV evidence that doesn't require the saturation probe: e.g., preemption *presence* (any
   sustained preempt events vs baseline zero) as specific supporting evidence with modest
   weight, and swap-in activity (`SWAP_IN_THRESHOLD` churn) if exported. The saturation
   probe stays as the strong signal; the hypothesis no longer collapses to 0.45 without
   it. (Note: `SaturationDwell` is currently unset on the histogram path
   (`internal/engine/stats.go:133-183`) — irrelevant today since KV is gauge-only, but
   worth an assertion if KV ever moves to histograms.)
4. **Margin abstention from §A.5** catches whatever residual ties remain, instead of the
   declaration-order coin flip.

**Trade-offs.** Specificity weighting is incremental and preserves auditability (each
Finding keeps its `Relevance`), but hand-tuned weights remain — the mitigation is that
specific evidence now dominates shared evidence *by construction*, making the ranking far
less weight-sensitive. A likelihood-ratio/Bayes reformulation would be more principled
but is a larger rewrite, harder to keep deterministic-and-explainable, and not required to
fix the observed failure modes. Adding the two simulated gauges introduces
`raw_observations`-source signals alongside histogram sources — `StatSource` labeling
(`internal/engine/stats.go:254-262`) already handles this per-signal.

---

## C. Investigation Output Semantics

### C.1 Proposed structured result

Extend — don't replace — the existing `Diagnosis`
(`internal/engine/evaluator.go:44-52`):

```go
type Diagnosis struct {
    Status    string `json:"status"` // NEW: "NO_INCIDENT" | "INCIDENT_DETERMINED" | "INCIDENT_UNDETERMINED"
    LikelyCause string `json:"likely_cause"` // empty unless INCIDENT_DETERMINED
    Confidence  string `json:"confidence"`   // only meaningful when determined
    ConfidenceScore float64 `json:"confidence_score"` // NEW: raw 0..1, next to the label
    DetectionSignals []string `json:"detection_signals"` // NEW: Stage-1 gate hits
    InsufficientEvidenceReason string `json:"insufficient_evidence_reason"` // NEW: e.g. "queue and KV within 0.08"
    Summary, Findings, Alternatives, Recommendations, Verification // unchanged
}
```

Design points:

- **Detection and root-cause are separate layers.** `DetectionSignals` answers *"is
  anything wrong"* (Stage 1); `LikelyCause` answers *"what"* (Stage 2). A consumer can
  alert on non-`NO_INCIDENT` status without depending on the cause label.
- **`Alternatives` should become structured** (`[]HypothesisSummary{Name, Confidence,
  KeySupportingFindings}`) rather than the current formatted strings with embedded
  percentages (`internal/engine/evaluator.go:79-84`). Backward-compat: keep
  `alternatives_considered` as strings, or add a parallel field.
- **Insufficient-evidence carries a reason string** — the margin, the tied hypotheses,
  and the number of signals that had usable data ("only 6 of 10 signals collected"). This
  is what makes `INCIDENT_UNDETERMINED` actionable rather than a shrug.
- **API layer:** `internal/api/server.go:93-142` needs no request changes (it already
  binds only ServiceName/StartTime/EndTime); the response JSON gains `status`. Empty
  `likely_cause` for `NO_INCIDENT` is the only behavioral change; document it.
- **Eval mapping:** `ExpectedDiagnosis` (`internal/eval/types.go:33-41`) gains a parallel
  expected-status map (healthy → `NO_INCIDENT`; faults → `INCIDENT_DETERMINED` + cause).
  `CalculateScenarioMetrics` then reports *detection* (TP/TN/FP/FN on status) and
  *discrimination* (Top-1/Top-3 conditional on determined status) as separate tables, and
  can count healthy-trials-landing-in-`UNDETERMINED` as a distinct quality metric.

---

## D. Evaluation Design

### D.1 Integrity of the existing design — what to keep and what to fix first

The core/holdout separation is sound and must be preserved: holdout variants
(`combined_kv_queue`, `partial_kv_preemption`) are only in the `holdout` preset
(`cmd/eval/main.go:23-34`) and were never used in core runs. **None of the numbers
proposed above derive from holdout outcomes.** But four measurement-validity defects
should be fixed *before* any post-change evaluation run, because they corrupt the metrics
this phase depends on:

1. **Delay units:** `TrialResult.DetectionDelay` (`internal/eval/types.go:57`) and
   `ScenarioMetrics.MeanDelay/MedianDelay/P95Delay` (`internal/eval/types.go:91-93`) are
   `time.Duration` with `_ms` JSON tags — they marshal as integer nanoseconds.
   (`ResourceBenchmark` already marshals ms correctly via `MarshalJSON` at
   `internal/eval/types.go:798-806` — replicate that pattern.)
2. **FP-rate mislabel:** `internal/eval/types.go:754` prints `m.DetectedPrecision` where
   the FP rate (`DetectedFP/Trials`) belongs — exactly the metric this phase turns on.
3. **Missing fault_id echo:** the simulator's `POST /faults` response contains no
   `fault_id` (`simulator/main.py:73-85`) while the runner parses one
   (`internal/eval/runner.go:56-60`) — logs show empty `(ID: )`
   (`internal/eval/runner.go:281`). Add `fault_id` to the simulator response (engine
   already generates it at `simulator/engine.py:212`).
4. **Unused ground-truth hook:** `GetEvalStatus` (`internal/eval/runner.go:432`) is never
   called in the trial flow. Call it post-injection to assert the active fault matches
   the intended scenario (integrity check per the 4B methodology), and post-trial to
   assert the fault is cleared.

Also fix `computeCalibration`'s loose `strings.Contains(alt, expected)`
(`internal/eval/types.go:402`) to use the exact `normalizeDiagnosis` matching used
everywhere else (`internal/eval/types.go:271-277`) — the mismatch silently inflates
calibration credit for substring-overlapping names.

### D.2 New scenarios — defined from the design, frozen before measurement

To test the all-clear without overfitting, add scenarios in a **validation tier** (run
after design freeze, distinct from core), so adding them can't retroactively count as
tuning core:

1. **healthy_load_oscillation** — no fault; periodic ±20% rps modulation around base 1.5.
   Target: `NO_INCIDENT`. Tests the Z-gate against realistic non-stationary noise (plain
   healthy is near-stationary and too easy).
2. **healthy_slow_drift** — rps ramps +30% over the window (below surge levels). Target:
   `NO_INCIDENT` or `INCIDENT_UNDETERMINED` — exercises the borderline band and proves the
   third state is reachable, not dead code.
3. **kv_exhaustion_half** — 7 long contexts instead of 14 (below reliable saturation).
   Target: `INCIDENT_DETERMINED`-KV *or* `INCIDENT_UNDETERMINED` — never silence. Tests
   the missed-incident edge.
4. **prefill_isolated** — elevated prompt sizes with arrival rate held so KV stays <0.90
   (requires the new prompt-length signal to diagnose; also the honest test of B.6's fix).
5. Keep **healthy** (plain) in core with expanded seeds — it's the primary FPR instrument.

**Overfitting discipline:** scenario parameters come from the design's documented
distinguishing boundaries (e.g., "half of the 14-context KV load"), are written into the
preset table before the first validation run, and the validation tier is never fed back
into weights. If a validation result forces a design change, the *changed* design re-runs
core first, then validation, then holdout **once**, frozen.

### D.3 Metrics exposing the FP vs missed-incident trade-off

- **Detection confusion matrix on status** (not cause): FPR (healthy → any incident
  status), FNR (fault → `NO_INCIDENT`), plus healthy→`UNDETERMINED` rate (noise
  sensitivity of Stage 2).
- **Discrimination conditional on detection:** Top-1/Top-3 among `INCIDENT_DETERMINED`
  trials only, so a conservative abstention can't masquerade as good discrimination and
  vice versa.
- **Abstention profile:** `UNDETERMINED` rate per scenario. Healthy ≈ 0 and
  ambiguous-tier high is the ideal; healthy-high or ambiguous-zero are both diagnosable
  pathologies.
- **Operating-point sweep:** run the healthy + core set across a grid of (Z-criterion,
  margin) and report FPR-vs-FNR pairs; pick the operating point from **core + healthy
  only**, document it in config, then a single frozen holdout run for confirmation. This
  is the honest way to "choose" thresholds — and per the standing constraint, none of this
  happens until implementation is approved.

---

## Deliverables

### 1. Exact files and functions involved

| File | Functions / locations | Role |
|---|---|---|
| `internal/engine/evaluator.go` | `Evaluate` (63-95), `evalQueueSaturation` (100-176), `evalKVCacheExhaustion` (181-267), `evalPromptPrefillDelay` (272-313), `evalConfigRegression` (318-378), `buildSummary` (385), `Diagnosis` (44-52) | all-clear branch, margin abstention, scoring rework, output struct |
| `internal/engine/investigation.go` | key list (88-99), deltas loop (164-187), `Evaluate` call (193) | new signal keys; possible gate placement |
| `internal/engine/stats.go` | `CompareWindows` (225-270) | nil-Z handling already correct; no change expected |
| `internal/collector/signals.go` | SignalKeys (13-23), `AllSignals` (136-142) | add avg_prompt_tokens + arrival rate |
| `internal/config/config.go` | (27, 41) | add `ZScoreThreshold`, `AbstentionMargin` |
| `internal/api/server.go` | `handleRunInvestigation` (93-142) | response contract (status field) |
| `internal/eval/types.go` | `ExpectedDiagnosis` (33-41), delay fields (57, 91-93), metrics (222-347), calibration (387-421, esp. 402), report (754) | expected-status map, FP/FN-on-status, unit fixes |
| `internal/eval/runner.go` | `runSingleTrial` (264-338), `GetEvalStatus` (432) | wire ground-truth assertion |
| `simulator/engine.py` | `set_fault` fault_id (212), metric exports (571-572) | echo fault_id in response (`simulator/main.py:73-85`) |
| `cmd/eval/main.go` | scenarioPresets (23-34) | validation-tier presets |

### 2. Root causes (with code references)

1. **No all-clear branch** — best-of-4 always names a cause
   (`internal/engine/evaluator.go:63-95`); eval counts any cause on healthy as FP
   (`internal/eval/types.go:249-255`) → FPR 100% by construction.
2. **Shared TTFT evidence awards full weight to three hypotheses** (queue 0.35 at
   `internal/engine/evaluator.go:129-140`, config 0.30 at `:330-341`, prefill 0.30 at
   `:284-295`) while only queue stacks TPOT-flat +0.20 (`:143-154`) → queue 0.55 floor
   beats KV-without-saturation 0.45 and prefill 0.45.
3. **KV is bimodal on one probe** — cacheSaturated or not
   (`internal/engine/evaluator.go:198-216`); below it, 0.45 max → loses to queue on
   ambiguous/mixed loads.
4. **Prefill's discriminating metric is never collected** —
   `simulated:avg_prompt_tokens` exported (`simulator/engine.py:571`) but absent from
   `internal/collector/signals.go:13-23` → prefill unfalsifiable, max 0.45, never Top-1.
5. **Flatness rules award confidence from noise**
   (`internal/engine/evaluator.go:143-154, 298-309, 347-361`) — inflates all hypotheses
   on healthy and low-signal trials.
6. **Tie-break by declaration order** (strict `>`, queue first,
   `internal/engine/evaluator.go:72-77`) — an unprincipled coin flip where abstention
   belongs.
7. **Measurement defects** — ns/ms delay tags (`internal/eval/types.go:57, 91-93`),
   FP-rate mislabel (`:754`), missing fault_id echo (`simulator/main.py:73-85` vs
   `internal/eval/runner.go:56-60`), unused `GetEvalStatus`
   (`internal/eval/runner.go:432`), loose calibration matching
   (`internal/eval/types.go:402`).

### 3. Proposed design (summary)

Two-stage decision — **Stage 1 gate** (Z-based where StdDev exists, pct fallback where
not; quiet → `NO_INCIDENT`) and **Stage 2 margin abstention** (near-tie →
`INCIDENT_UNDETERMINED` with reason) — plus **specificity-weighted scoring**
(specific/shared/refuting evidence classes; flatness becomes refutation), **two new
collector signals** (avg_prompt_tokens, arrival rate), **structured output** with
detection layer separate from root-cause layer, and a **validation scenario tier** with an
FPR-vs-FNR operating-point sweep on core+healthy only. Trade-offs are stated inline in
§A.5/§B.6: the gate's tightness trades FPR against FNR (mitigated by the
borderline→`UNDETERMINED` band); specificity weighting remains hand-authored but becomes
far less ranking-sensitive; no likelihood-ratio rewrite is needed for the observed
failures.

### 4. Tests required

- **Engine unit tests** (`internal/engine/stats_test.go` pattern, evaluator at 50
  AnomalyThreshold): quiet deltas → `NO_INCIDENT` (the currently-impossible case); each
  fault's delta signature → correct cause + `INCIDENT_DETERMINED`; near-tie deltas →
  `INCIDENT_UNDETERMINED` with correct reason; nil-Z deltas (histogram-sourced
  TTFT/TPOT) handled by the pct fallback; flatness-as-refutation subtracts from the
  *competing* hypothesis; KV partial-credit path (preemptions without cacheSaturated) now
  beats queue on non-queue-signature deltas.
- **Collector test:** new signals produce `DeltaCompare` entries from a fake Prometheus
  fixture (both windows, gauge path).
- **Contract tests:** `Diagnosis` JSON — `likely_cause` empty on `NO_INCIDENT`, `status`
  present; API handler returns it verbatim.
- **Eval harness tests:** healthy trials map to TN under the new expected-status logic;
  delay fields marshal as milliseconds (regression test for the ns defect); report prints
  FP rate at `internal/eval/types.go:754`; calibration uses exact matching.
- **Runner test:** `GetEvalStatus` assertion fires on fault-type mismatch (feed a
  stubbed simulator response).
- **Simulator test (python):** `POST /faults` response includes `fault_id` matching
  `eval_status.active_fault_id`.

### 5. Implementation order

1. **Measurement validity first** (no engine behavior change): delay-field ms marshaling,
   report FP-rate fix, calibration exact-match, simulator fault_id echo, wire
   `GetEvalStatus` assertions. *Rationale: every later metric depends on these being
   true.*
2. **`Diagnosis.Status` + Stage-1 gate** in `Evaluate`; healthy/core run → verify FPR
   collapses without hurting core Top-1.
3. **Stage-2 margin abstention** + structured alternatives/reason; core run → inspect
   abstention rate.
4. **New signals** (collector + investigation keys + config fields).
5. **Scoring rework** (specificity classes, flatness→refutation, KV partial credit).
6. **Validation tier + sweep harness**; freeze operating point from core+healthy.
7. **Single frozen holdout run** for confirmation — reported as-is, no iteration on it.

Each step is independently testable and leaves the engine deterministic; steps 2–3 alone
should eliminate the 100% healthy FPR and give the abstention machinery, while steps 4–5
are what make prefill diagnosable and de-bimodalize KV.

---

*Phase 4C audit — read-only design review. Implementation has not begun and awaits
approval.*
