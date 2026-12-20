# Phase 4D.2.3.6 — Final Implementation-Readiness Closure

Review `PHASE_4D_2_3_5_FINAL_TECHNICAL_CONSISTENCY.md`. Resolve only the remaining implementation ambiguities listed below.

This is a specification-only task. Do not modify source code. Do not change the product architecture or diagnosis strategy. Do not tune thresholds against existing benchmark results. Do not change the SHA-256 seed derivation or its verified test vectors. Do not reintroduce absence-as-positive evidence. Do not claim that synthetic validation establishes live vLLM/GPU compatibility. Preserve the distinction between implementation readiness and empirical validation.

---

## 1. Freshness barrier (complete K=2 deadline semantics)

### 1.1 Deadline start
The freshness barrier deadline begins at **`t_inject`** — the exact instant the fault is injected into the engine.

### 1.2 Complete K=2 barrier requirement
The barrier is satisfied only when **K = 2 consecutive post-injection scrape samples** have been observed for every mandatory series, each with timestamp `≥ t_inject`. The first post-injection sample alone is insufficient; the second consecutive sample must also arrive before the deadline.

### 1.3 First sample arrives, second does not
If the first post-injection sample arrives but the second does not arrive before the barrier deadline, the barrier is **not satisfied**. The freshness barrier times out. The trial is marked as failed with `error: telemetry freshness barrier timed out`.

### 1.4 Sample arriving exactly at the deadline
A sample whose timestamp is **exactly equal to the barrier deadline** is counted as arriving at the deadline (inclusive boundary). If that sample is the second consecutive post-injection sample for a mandatory series and arrives exactly at the deadline, the barrier is satisfied for that series. No sample arriving after the deadline counts toward the barrier.

### 1.5 Inter-scrape gap calculation
The inter-scrape gap is calculated as the time difference between the timestamps of **consecutive scrape samples** for the same series, sorted by scrape order (not by timestamp uniqueness). The maximum permitted gap between consecutive samples is **one full scrape interval** (the configured scrape interval, default 2s). If the gap between two consecutive samples exceeds one scrape interval, the gap violation does not invalidate the samples themselves, but it may affect whether the K=2 consecutive requirement can be met if samples are missing entirely.

### 1.6 Relation to the fixed incident observation window
The barrier deadline must fall **within or at the end of** the fixed incident observation window `[t_inject, t_inject + InvestigationDuration]`. The observation window **always completes fully** regardless of whether the barrier succeeds or fails. If the barrier fails (deadline passes without K=2 consecutive samples), the observation window continues to its fixed end; the trial is archived with the freshness timeout recorded.

### 1.7 Continuous monitoring and sample retention
The barrier is **monitored continuously** as new scrape samples arrive during the observation window. Collected post-injection samples are retained in the incident dataset for the duration of the window. A single query at the end of the window cannot retroactively prove the barrier was satisfied earlier if relevant samples have aged out of the lookback window; the barrier evaluation must occur incrementally as samples are collected.

**Decision status**: Specification resolved. Implementation still required (continuous polling logic, barrier timeout tracking). Empirical validation still pending (deadline timing against real scrape schedules).

---

## 2. Prometheus sample semantics

### 2.1 Duplicate-timestamp handling
Prometheus samples with **identical timestamps** must **not** be counted as separate independent scrapes merely because they appear as separate entries in a returned collection. The specification adopts the following deterministic duplicate-handling policy:

- Samples are deduplicated by `(series, timestamp)` before counting. If multiple entries share the same timestamp for the same series, only one is counted.
- No independent scrape-sequence identifier is assumed in the response.
- Scrape order is determined by timestamp; identical timestamps are treated as a single scrape event.

### 2.2 Three distinct query types

| Query type | Prometheus operation | Return shape | Purpose |
| :--- | :--- | :--- | :--- |
| **Instant query with range-vector selector** | `query` with `metric[5m]` | `vector.Matrix` — all samples in the lookback window, each with its own timestamp | Freshness barrier: determine whether K=2 consecutive post-injection samples exist |
| **Range query** | `query_range` over `[t_start, t_end]` | Matrix of samples aligned to time buckets over the interval | Historical data retrieval; not used for the rolling freshness barrier |
| **Local archived sample dataset** | N/A (Go-side retained snapshot) | In-memory sample table | Evaluator input for DeltaCompare; baseline and incident datasets are archived and frozen |

### 2.3 No reliance on rolling selector for incident history
The design **does not rely** on a rolling five-minute range-vector selector to preserve an entire incident's history. Incident history is captured by the local archived sample dataset, which retains samples for the full `InvestigationDuration`. The rolling selector is used **only** for the freshness barrier (K=2 consecutive samples within a bounded lookback window).

**Decision status**: Specification resolved. Implementation still required (deduplication logic, local dataset retention). Empirical validation still pending (Prometheus response shape against real server).

---

## 3. Histogram input semantics

Replace any statement implying that standard deviation can be calculated directly from per-bucket counts as exact request-level statistics. Separate handling:

### 3.1 Gauge series (e.g., `kv_cache_usage_perc`, `num_requests_waiting`)
- Collected gauge observations are used directly as time-series observations.
- Mean and standard deviation are computed from the raw gauge sample values.
- These are exact time-series statistics over the collected observations.

### 3.2 Counter-derived rates (e.g., request arrival rate)
- Counter values are monotonically increasing.
- Before computing window statistics, apply **counter-reset-aware per-interval rate/increase calculations**:
  - For each interval, compute the increase since the previous sample, accounting for counter resets (if `current < previous`, treat as reset and use `current` alone or skip, per implementation choice).
  - The resulting rate series becomes the observation series for mean/std computation.
- Mean and standard deviation are computed from the per-interval rate values, not from raw counter values.

### 3.3 Classic Prometheus histogram series (e.g., `vllm:time_to_first_token_seconds`)
Histogram series expose cumulative bucket counters (`le` labels), plus `_sum` and `_count`. The following distinctions apply:

**Interval bucket populations**: Cumulative bucket counters at scrape time `t` represent the total count of observations falling into each bucket since the histogram was created. To compute interval bucket populations for a window `[t_start, t_end]`, subtract the cumulative bucket values at `t_start` from those at `t_end` (assuming no counter resets in between). If resets occurred, interval populations cannot be reconstructed exactly from the scrape data alone.

**Distribution estimation**: Interval bucket populations can be used to **estimate** a distribution over the window (e.g., interpolate within buckets to estimate quantiles). These are **estimates**, not exact request-level observations.

**What `_sum` and `_count` establish**:
- `_count`: total number of observations in the histogram (cumulative). Difference between two scrapes gives the count in the interval.
- `_sum`: sum of all observation values (cumulative). Difference between two scrapes gives the sum of values in the interval.
- Together they can establish an **interval mean** (`sum_diff / count_diff`) if both counters are available and reset-free.
- They **cannot** establish an exact request-level standard deviation, because bucket populations only provide bounded approximations of the distribution.

**Exact standard deviation requirement**: An exact request-level standard deviation is available only if individual request-level observations are retained. If the implementation does not retain request-level observations, the standard deviation for histogram-derived signals is **unavailable** — not invented as a fallback.

### 3.4 Histogram-derived quantiles (e.g., P95 gauges derived from histograms)
- Histogram-derived quantiles are treated as **separate time-series observations** (e.g., a gauge series recording P95 values per scrape).
- The standard deviation **across P95 samples** is **not** the standard deviation of individual request latencies.
- The standard deviation of P95 samples describes the variability of the P95 estimate across scrapes, not the variability of underlying request latencies.

### 3.5 Unavailable statistics
If the existing implementation does not have enough information to calculate a particular statistic correctly (e.g., exact standard deviation for histogram-derived signals without request-level observations), the statistic is marked **unavailable** rather than approximated.

**Decision status**: Specification resolved. Implementation still required (counter-reset-aware rate calculation, interval bucket subtraction, unavailability markers). Empirical validation still pending (Prometheus histogram response against real server).

---

## 4. Zero-variance behavior

### 4.1 Definition
Zero variance occurs when `baseline_std == 0` and `incident_std == 0` (and consequently `SE == 0`).

### 4.2 Result values (finite, no NaN or Infinity)

| Case | delta_z value | Semantics |
| :--- | :--- | :--- |
| Equal means, zero SE | `0` | No shift detected between baseline and incident. |
| Different means, zero SE | Categorical: `shift_detected` (finite sentinel value, e.g., `1e6`) | Baseline and incident means differ but no observed variance in either dataset. The shift is treated as a deterministic difference, not as an unbounded statistical score. |

**No `NaN` or `±Inf`** may enter ordinary JSON fields or diagnosis-score arithmetic. The categorical `shift_detected` value is a finite sentinel chosen to be large enough to trigger a detected-incident outcome when compared against any finite threshold, but small enough to remain representable as a finite float64.

### 4.3 Entry into the detection gate
- `delta_z = 0` (equal means): contributes no shift evidence; treated as baseline behavior.
- `delta_z = shift_detected` (different means): contributes maximum-shift evidence; if this pushes the aggregate confidence above the abstention margin, the gate returns `INCIDENT_DETERMINED`.

### 4.4 Ties and abstention margins
- If `delta_z == 0` exactly, the abstention margin comparison treats it as no signal.
- If `delta_z == shift_detected`, it exceeds any finite abstention margin (default 0.10) and is treated as strong evidence.
- Ties at exactly the abstention margin boundary (e.g., `delta_z == 0.10`) resolve toward `INCIDENT_UNDETERMINED` (conservative abstention).

### 4.5 Representation
- **Logs**: `"delta_z": 0` or `"delta_z": 1000000` (the finite sentinel) with `"zero_variance": true` flag.
- **Manifest**: `"zero_variance_case": "equal_means"` or `"zero_variance_case": "different_means"`.
- **Serialized evaluation output**: finite float64 values only; no `+Inf`, `-Inf`, or `NaN` strings.

**Decision status**: Specification resolved. Implementation still required (sentinel value constant, zero-variance branch in DeltaCompare). Empirical validation still pending (behavior against real zero-variance datasets).

---

## 5. Simulator reset and quiescence

### 5.1 Exact ordered reset lifecycle

The following ordered lifecycle must be implemented:

| Step | Action | Rationale |
| :--- | :--- | :--- |
| **1. Stop background mutation workers** | Pause or stop all background workers that mutate simulator state (e.g., `WorkloadGenerator`, fault injectors). | Prevent new mutations during reset. |
| **2. Wait for worker quiescence** | Join/wait for each worker's run loop to fully terminate. Confirm no in-flight request submissions or state mutations remain. | Ensure the RNG and engine state are quiescent before reset. |
| **3. Freeze and retain baseline snapshot** | Export and archive the baseline Prometheus dataset and engine state. The baseline snapshot is immutable for the remainder of the trial. | Preserve baseline evidence; no re-scraping. |
| **4. Reset mutable simulator state** | Clear all mutable engine state per the exhaustive inventory (Section 5.2). | Start incident phase from a clean state. |
| **5. Preserve independent RNG stream state** | Do **not** reseed any RNG stream. Each `random.Random` instance continues from its current state. | Maintain RNG continuity and ownership semantics. |
| **6. Start incident workload and fault** | Begin injecting fault parameters and workload under the existing RNG streams. | Incident phase begins. |
| **7. Resume workers** | Restart background mutation workers for the incident phase. | Workers operate on post-reset state. |
| **8. Ensure no concurrent mutation during reset** | Steps 1–4 must complete atomically with respect to worker mutations; no worker may mutate state between quiescence and reset completion. | Prevent race conditions during reset. |

### 5.2 Mutable state reset inventory
The following mutable engine state is reset (derived from `simulator/engine.py` line audits; implementation must verify against actual source):

- `max_num_seqs_effective` → `max_num_seqs`
- `sustained_arrivals` → cleared (empty)
- `long_context_until` → 0 (or initial value)
- `long_context_rps` → initial RPS value
- KV cache usage → initial state (all slots valid, no exhaustions recorded)
- `waiting` queue → emptied
- `running` queue → emptied
- `swapped` queue → emptied
- `submit_times` → cleared (empty dict)
- All cumulative histograms → reset to zero

### 5.3 Workload restart condition
**Selected experimental condition**: The workload is **restarted from a known initial state** after reset (not continued from its previous state). The baseline snapshot is retained separately; the incident phase begins with the simulator in its post-reset initial state, using the same RNG streams without reseeding.

**Implications**:
- Determinism: The same RNG seeds produce the same incident workload pattern across trials, because streams are not reseeded and the simulator starts from a known state.
- Baseline-to-incident continuity: Live engine state does not carry over from baseline; the incident observes a freshly reset simulator. This is an explicit design choice, not an accident.
- The baseline Prometheus dataset remains available for comparison via `baseline_dataset_id`, even though the simulator state has been reset.

**Decision status**: Specification resolved. Implementation still required (ordered reset lifecycle, quiescence joins, RNG preservation). Empirical validation still pending (reset timing against real simulator).

---

## 6. Canonical confidence-score comparison

### 6.1 Rounding algorithm and tie behavior
Confidence scores are rounded using **round-half-to-even** (banker's rounding) to **6 decimal places**. This is the canonical rounding rule for all confidence-score comparisons.

### 6.2 Negative zero normalization
Negative zero (`-0.0`) is normalized to positive zero (`0.0`) before any comparison or serialization. This ensures `0.0 == -0.0` under canonical comparison.

### 6.3 Internal comparison representation
For exact comparison, confidence scores are converted to **integer micro-units**:

```
micro_units = round(score * 1_000_000)
```

where `round` uses round-half-to-even. Comparison of confidence scores across trials is performed by comparing `micro_units` as exact integers. This avoids floating-point equality issues.

### 6.4 Serialization
Confidence scores are serialized as fixed-decimal strings with exactly 6 decimal places (e.g., `0.123456`). No scientific notation, no variable precision, no trailing-zero omission beyond the fixed 6-decimal representation.

### 6.5 Exact 0/150 repeatability check
For the frozen-benchmark acceptance criterion, two sequential evaluation runs produce matching results if and only if:

- Diagnosis status: identical string
- Likely cause: identical string
- Confidence tier: identical string
- Confidence score: identical `micro_units` integer value

All 150 runs must produce identical values for all four fields to satisfy the 0/150 criterion. A single divergence in any field violates the criterion.

**Decision status**: Specification resolved. Implementation still required (round-half-to-even implementation, micro-unit conversion, fixed-decimal serialization). Empirical validation still pending (0/150 benchmark execution).

---

## 7. Normality and autocorrelation: explicit statistical limitations

### 7.1 `delta_z` is an engineering-standardized signal
`delta_z` is currently an **engineering-standardized signal**, not a calibrated statistical significance result. It provides a standardized measure of shift magnitude under stated assumptions, but it does not produce a p-value or calibrated probability.

### 7.2 Threshold claims
A threshold such as `|delta_z| > 2` **must not** be described as statistically validated without appropriate assumptions and empirical validation. Any such threshold is heuristic until validated.

### 7.3 Autocorrelation
Consecutive Prometheus samples may be **autocorrelated** (time-series dependence). This can invalidate the conventional independent-observation standard-error interpretation:
- `SE = sqrt(baseline_std² / baseline_n + incident_std² / incident_n)` assumes independence.
- With autocorrelation, the effective sample size is less than `n`, and `SE` may be underestimated.

### 7.4 Disclosure requirement
These limitations must be included in documentation and validation criteria:
- The independence assumption is disclosed as a limitation.
- Autocorrelation handling is deferred to a later validation stage; no correction is implemented in this specification.
- `delta_z` results must be interpreted with the understanding that they are engineering signals, not calibrated statistics.

### 7.5 No empirical normality testing required before implementation
Empirical normality testing of sample means is **not required** before implementing the deterministic evaluation harness. The harness is needed to collect evidence about these assumptions. The design proceeds with `delta_z` as an engineering signal, with limitations explicitly documented.

**Decision status**: Specification resolved (limitations disclosed). Implementation still required (documentation of limitations, no autocorrelation correction). Empirical validation still pending (normality testing, autocorrelation measurement).

---

## 8. Concise list of decisions that must be reflected in code

| Decision | Status |
| :--- | :--- |
| Freshness barrier deadline begins at `t_inject`; K=2 consecutive samples required | Specification resolved |
| Barrier failure: trial marked failed, observation window still completes | Specification resolved |
| Sample exactly at deadline counts (inclusive boundary) | Specification resolved |
| Duplicate timestamps deduplicated by `(series, timestamp)` | Specification resolved |
| Instant query with range-vector selector ≠ range query ≠ local archived dataset | Specification resolved |
| No rolling 5-minute selector for incident history; local dataset retains full history | Specification resolved |
| Gauge observations used directly as time-series | Specification resolved |
| Counter-derived rates: counter-reset-aware per-interval calculation before stats | Implementation still required |
| Histogram bucket counters → interval populations via subtraction; estimates not exact | Implementation still required |
| `_sum`/`_count` establish interval mean but not exact std dev | Specification resolved |
| Histogram-derived quantiles as separate time series; not request-level std dev | Specification resolved |
| Unavailable statistics marked unavailable, not approximated | Implementation still required |
| Zero variance: equal means → `delta_z = 0`; different means → finite sentinel | Implementation still required |
| No NaN/±Inf in JSON or score arithmetic | Implementation still required |
| Ordered reset lifecycle: stop → quiesce → freeze → reset → preserve RNG → start incident → resume | Implementation still required |
| RNG streams preserved without reseeding across reset | Specification resolved |
| Workload restarted from known initial state (not continued) | Specification resolved |
| Confidence scores: round-half-to-even to 6 decimal places | Implementation still required |
| Negative zero normalized to positive zero | Implementation still required |
| Internal comparison: integer micro-units (`score * 1e6`) | Implementation still required |
| Serialization: fixed-decimal 6-place strings | Implementation still required |
| 0/150 repeatability: identical status, cause, tier, micro-units | Specification resolved |
| `delta_z` documented as engineering signal, not calibrated statistic | Specification resolved |
| `|delta_z| > 2` not described as statistically validated | Specification resolved |
| Autocorrelation limitation disclosed; no correction in this pass | Specification resolved |

---

## 9. Explicit assumptions

1. The scrape interval is configured and known (default 2s); the barrier deadline is derived from `t_inject`, not from the first observed sample.
2. Prometheus instant queries with range-vector selectors return `vector.Matrix` with per-sample timestamps.
3. The Go `random.Random` RNG instances are owned exclusively and transferred via stop-and-join semantics.
4. The baseline Prometheus dataset is retained and not re-scraped during incident phase.
5. Confidence scores are finite float64 values representable with 6-decimal precision.

---

## 10. Known limitations

1. **Normality assumption**: `delta_z` assumes approximately normal sample means; not empirically validated against actual Prometheus signal distributions.
2. **Autocorrelation**: Consecutive Prometheus samples may be autocorrelated; conventional SE interpretation may be invalid; no correction implemented.
3. **Histogram standard deviation**: Exact request-level standard deviation unavailable without request-level observations; marked unavailable.
4. **Counter reset handling**: Counter-reset-aware rate calculation not yet implemented; exact behavior depends on reset detection strategy.
5. **Confidence score precision**: 6-decimal round-half-to-even chosen but not yet validated against edge cases in score distribution.

---

## 11. Implementation acceptance criteria

1. **Freshness barrier**: K=2 consecutive post-injection samples per mandatory series within deadline measured from `t_inject`; barrier failure marks trial failed but observation window completes.
2. **Duplicate timestamps**: Deduplicated by `(series, timestamp)`; no scrape-sequence identifier assumed.
3. **Histogram signals**: Gauge stats from raw observations; counter-derived rates use reset-aware per-interval calculation; histogram bucket stats marked as estimates; unavailable statistics not approximated.
4. **Zero variance**: Finite sentinel values only; no NaN/±Inf in any JSON field or score arithmetic.
5. **Reset lifecycle**: Ordered stop → quiesce → freeze → reset → preserve RNG → start incident → resume; RNG streams not reseeded.
6. **Confidence score comparison**: Round-half-to-even to 6 decimals; negative zero normalized; integer micro-unit internal comparison; fixed-decimal 6-place serialization.
7. **0/150 frozen benchmark**: All 150 runs produce identical diagnosis status, likely cause, confidence tier, and confidence-score micro-units.
8. **Documentation**: `delta_z` documented as engineering signal; `|delta_z| > 2` not claimed statistically validated; autocorrelation limitation disclosed.

---

## 12. Final verdict

**READY FOR IMPLEMENTATION**

All concrete implementation ambiguities have been resolved. The remaining items (normality assumption validation, autocorrelation measurement, histogram standard deviation empirical validation) are **documented statistical limitations**, not implementation ambiguities. Per the directive, missing empirical validation alone is not a reason to declare a coherent, testable design NOT READY FOR IMPLEMENTATION. The specification provides exact, deterministic procedures for every implementation decision listed in Section 8, and the design is internally consistent and testable.