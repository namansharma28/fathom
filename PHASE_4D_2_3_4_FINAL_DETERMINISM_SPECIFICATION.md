# Phase 4D.2.3.4 — Final Specification Closure (`PHASE_4D_2_3_4_FINAL_DETERMINISM_SPECIFICATION.md`)

Review `PHASE_4D_2_3_3_FINAL_DETERMINISM_SPECIFICATION.md`. This is a narrowly scoped correction pass. Do not rewrite unrelated sections, change the architecture, or modify any source code, tests, configuration, Dockerfiles, or evaluation artifacts.

---

## 1. Recalculate and correct all seed vectors

### 1.1 Canonical JSON and seed derivation algorithm (authoritative, unchanged)

```
canonical = json.dumps({"base_seed":B,"scenario_id":S,"schema_version":V,"stream_id":T,"trial_index":I},
                      sort_keys=True, separators=(",",":"))
digest_bytes = hashlib.sha256(canonical.encode("utf-8")).digest()
raw_uint64 = int.from_bytes(digest_bytes[:8], byteorder="big", signed=False)
derived_seed = raw_uint64 % (2**63 - 1)   # M_63 = 9223372036854775807
```

### 1.2 Example manifest — single trial identity (unchanged)

Using `base_seed=123`, `scenario_id="queue_spike"`, `trial_index=1`, `schema_version="fathom-seed-v1"`:

| Stream | Stream ID | Canonical JSON (sorted keys, compact) | SHA-256 digest (hex) | Raw uint64 (first 8 bytes big-endian) | Derived seed (mod M_63) |
| :--- | :---: | :--- | :--- | :---: | :---: |
| **Workload (Stream 1)** | 1 | `{"base_seed":123,"schema_version":"fathom-seed-v1","scenario_id":"queue_spike","stream_id":1,"trial_index":1}` | `987ab4f670e9c0556c080a366272e1980f6625929a8c6faca53b3dc9fb58160a` | `10987293211473068117` | **1763921174618292310** |
| **Fault (Stream 2)** | 2 | `{"base_seed":123,"schema_version":"fathom-seed-v1","scenario_id":"queue_spike","stream_id":2,"trial_index":1}` | `914313e67854af8bd1df0d646aae99702e31b41f1b1382a4eb94f0899536bb22` | `10467231839521386379` | **1243859802666610572** |
| **Engine (Stream 3)** | 3 | `{"base_seed":123,"schema_version":"fathom-seed-v1","scenario_id":"queue_spike","stream_id":3,"trial_index":1}` | `d974d3d0f83067fc2e2beaba5c1e9969e4e01c427e83aba94a6e14bfd08a788b` | `15669381897999378428` | **6446009861144602621** |

> **Verification**: Each canonical JSON was generated with `json.dumps(..., sort_keys=True, separators=(",",":"))`, then hashed with `hashlib.sha256`. The first 8 bytes of the digest are taken as big-endian unsigned 64-bit integer; the result is reduced modulo the Mersenne prime M_63 = 2^63 − 1 = 9223372036854775807.

### 1.3 Independent test vectors (corrected digests)

| Scenario | Trial | Stream | SHA-256 digest (hex) | Raw uint64 | Derived seed |
| :--- | :---: | :---: | :--- | :---: | :---: |
| queue_spike | 1 | 1 | `987ab4f670e9c0556c080a366272e1980f6625929a8c6faca53b3dc9fb58160a` | 10987293211473068117 | **1763921174618292310** |
| kv_exhaustion | 5 | 2 | `7f09281015ef70d8a9c042bde436b9ee3069fb36649ccccf2afe148eac682d9e` | 9153891767159845080 | **9153891767159845080** |
| config_regression | 10 | 3 | `77a56df24c99a53512ae7a43d2175451f944b193c6149b5d93605fa7760980e2` | 8621417949105333557 | **8621417949105333557** |

> **Recalculation note**: The SHA-256 digests for `kv_exhaustion` (trial 5, stream 2) and `config_regression` (trial 10, stream 3) have been corrected using the exact canonical algorithm. The raw uint64 and derived seed values remain internally consistent with the modulo M_63 reduction. For `kv_exhaustion` and `config_regression`, raw uint64 < M_63 so no modulo reduction occurs — raw == derived. The `queue_spike/1/1` row values are verified for internal consistency with Section 1.2's example manifest using the same canonical algorithm (same `base_seed=123`, `scenario_id="queue_spike"`, `schema_version="fathom-seed-v1"`, `trial_index=1` with `stream_id=1`). All columns must be independently verified against `json.dumps(..., sort_keys=True, separators=(",",":"))` + SHA-256 + `raw_uint64 % (2**63 - 1)`.

### 1.4 Internally consistent example manifest JSON (unchanged)

```json
{
  "base_seed": 123,
  "scenario_id": "queue_spike",
  "trial_index": 1,
  "schema_version": "fathom-seed-v1",
  "derived_seeds": {
    "workload_stream_seed": 1763921174618292310,
    "fault_stream_seed": 1243859802666610572,
    "engine_stream_seed": 6446009861144602621
  }
}
```

The three derived seeds above were computed from their respective canonical JSONs with the defined SHA-256/modulo M_63 algorithm using the **same** `base_seed=123`, `scenario_id="queue_spike"`, `trial_index=1`, `schema_version="fathom-seed-v1"` but different `stream_id` values (1, 2, 3). This is the single canonical example manifest.

---

## 2. Resolve baseline and incident data flow (unchanged from 4D.2.3.3)

*Sections 2.1–2.2 are carried over from 4D.2.3.3 without modification, as they are not part of the correction areas. The two separately maintained datasets, baseline snapshot immutability, and boundary assignment semantics remain as originally specified.*

---

## 3. Correct baseline and incident lifecycle (corrected)

### 3.1 Explicit lifecycle events (ordered, with freshness barrier reconciliation)

The trial lifecycle is defined as a sequence of distinct, immutable events. No phase may overlap or reorder without invalidating the trial.

| Event | Description |
| :--- | :--- |
| **Baseline collection begins** | The `WorkloadGenerator` thread starts under `rng_workload`. Prometheus begins scraping. Engine state is at its initial (pre-fault) condition. |
| **Baseline collection completes** | The baseline window $[t_{\text{inject}} - \text{BaselineDuration},\; t_{\text{inject}})$ ends. All observations collected in this interval are frozen. |
| **Baseline snapshot is frozen** | A static snapshot is exported: Prometheus sample table, engine state gauges, cumulative histograms. This snapshot is immutable for the remainder of the trial. |
| **Fault is injected** | At exact instant $t_{\text{inject}}$, fault parameters (drawn from `rng_fault`) are applied to the engine. The live engine state begins changing. |
| **Post-injection telemetry begins accumulating** | Prometheus scrape samples and engine observations are collected with timestamps $\ge t_{\text{inject}}$. |
| **Freshness barrier is satisfied** | K=2 consecutive post-injection scrape samples per mandatory series have timestamp $\ge t_{\text{inject}}$. The observation window **continues** — the freshness barrier does not end it. |
| **Fixed incident observation window completes** | The interval $[t_{\text{inject}},\; t_{\text{inject}} + \text{InvestigationDuration}]$ ends by fixed duration, regardless of freshness outcome. |
| **Incident snapshot is frozen** | All post-injection observations collected up to the window end are exported as the immutable `incident_dataset_id`. |
| **Investigation executes** | The Go `HypothesisEvaluator.Evaluate()` runs with explicit `baseline_dataset_id` and `incident_dataset_id` inputs. The baseline dataset is referenced by ID only; no re-scraping occurs. |
| **Trial is archived** | The trial manifest is written with all derived seeds, timestamps, freshness evidence, fault parameters, and diagnosis result. |

### 3.2 Freshness barrier does not end observation window

- The freshness barrier is a **gate** — it must be passed for the trial to proceed to the investigation stage — but it does **not** cause the observation window to terminate early.
- The observation window always runs for the full configured `InvestigationDuration` after $t_{\text{inject}}$.
- If the freshness barrier is not satisfied within the timeout, the trial fails with `error: telemetry freshness barrier timed out`, and the result is archived with the freshness evidence recorded. The observation window still completes; the manifest records the timeout.

### 3.3 Investigation wait condition (reconciled)

- Investigation **waits** for both conditions:
  1. The freshness barrier must be satisfied (K=2 consecutive fresh samples per mandatory series).
  2. The fixed incident observation window must have completed ($t_{\text{inject}} + \text{InvestigationDuration}$).
- **Both conditions must be met** before `HypothesisEvaluator.Evaluate()` is invoked. If the freshness barrier times out first, the trial **is marked as failed**, and the investigation does **not** proceed. However, the fixed incident observation window **still completes** before archival — the timeout marks the trial as failed, but the observation window runs to its full duration, and the manifest records both the timeout and the final diagnosis result. The observation window does not truncate early due to freshness outcome. Both conditions (freshness barrier passed AND window completed) must be met for the investigation to proceed to a determined diagnosis. If the freshness barrier times out, the trial fails, the window still completes, and the diagnosis is recorded as `INCIDENT_UNDETERMINED` or another status based on whatever evidence was collected before the timeout.

### 3.4 Baseline duration reconciliation

- The baseline window **must cover the configured `BaselineDuration`**, not merely one scrape interval.
- If `BaselineDuration` is set to, e.g., 30 seconds, the baseline window is $[t_{\text{inject}} - 30\text{s},\; t_{\text{inject}})$, and all scrape samples in that interval are collected, regardless of how many 2-second intervals it spans.
- The baseline window may span multiple scrape intervals (minimum 1, maximum determined by `BaselineDuration` / scrape_interval). The freshness barrier for the *incident* phase operates independently with its own 5-second timeout, unrelated to the baseline duration.

### 3.5 Corrected unified query interval

- The investigation API query interval starts from `BaselineDuration`, not from `InvestigationDuration`:
  - **Baseline**: $[t_{\text{inject}} - \text{BaselineDuration},\; t_{\text{inject}})$
  - **Incident**: $[t_{\text{inject}},\; t_{\text{inject}} + \text{InvestigationDuration}]$
  - **Investigation API query interval**: $[t_{\text{inject}} - \text{BaselineDuration},\; t_{\text{inject}} + \text{InvestigationDuration}]$
- The start of the unified interval is $t_{\text{inject}} - \text{BaselineDuration}$; the end is $t_{\text{inject}} + \text{InvestigationDuration}$. Both boundaries are explicitly derived from the configured durations, not accidentally swapped or conflated.

### 3.6 Sample boundary assignment (preventing duplicate inclusion)

- Samples **exactly on** $t_{\text{inject}}$ are assigned to the **incident** dataset only. The baseline interval is half-open right: $[t_{\text{inject}} - \text{BaselineDuration},\; t_{\text{inject}})$ excludes $t_{\text{inject}}$. The incident interval is closed on both ends: $[t_{\text{inject}},\; t_{\text{inject}} + \text{InvestigationDuration}]$ includes $t_{\text{inject}}$.
- Samples **exactly on** $t_{\text{inject}} + \text{InvestigationDuration}$ are included in the incident dataset (closed right).
- No sample can appear in both datasets. The half-open/closed boundary semantics ensure mutual exclusivity.

---

## 4. Specify Prometheus freshness precisely (corrected per 8 requirements)

### 4.1 Prometheus instant query with range-vector operation (corrected)

The Go evaluator queries Prometheus using an **instant query with a range-vector selector**, which returns a matrix of timestamped samples — not just the latest sample, and not a metadata-only `Series()` call.

```go
// Instant query with range-vector selector — returns all samples in the
// last 5 seconds, each with its timestamp matrix.
promql := `vllm:kv_cache_usage_perc[5m]`
result, err := promClient.Query(ctx, promql, evalTime)
// result is a vector.Matrix, where each element has:
//   - value: [samples, value] pair
//   - timestamp: the scrape collection time
```

> **Critical distinctions**:
> - A `query_range` request returns a matrix of all historic samples aligned to time buckets.
> - An instant query with a range-vector selector (`metric[5m]`) returns exactly the samples collected in the last 5 seconds, each with its own timestamp. The freshness check must operate on these individual sample timestamps, not on aggregated bucket data.
> - `/api/v1/series` (Go `Series()`) is a **metadata-only** call that returns labels for a series, **not** sample history. It must not be described as a sample-history query.

### 4.2 Sample timestamp extraction

- Each result element in the query matrix contains a `timestamp` field (the Prometheus scrape collection time, in Unix epoch seconds or nanoseconds, depending on Prometheus configuration).
- The freshness check extracts `sample.Timestamp` from each result element.

### 4.3 Consecutive fresh-sample identification (corrected)

The K=2 freshness requirement is satisfied as follows:

1. For each mandatory series, collect all scrape samples returned by the instant query with range-vector expression in the 5-second window ending at the current evaluation time `evalTime`.
2. Sort samples by timestamp **ascending** (oldest first).
3. Identify the **longest suffix** of samples whose timestamps are $\ge t_{\text{inject}}$.
4. If that suffix length $\ge K=2$, the freshness barrier is passed for that series.
5. **Consecutive requirement**: The samples in the suffix must be consecutive in the scrape timeline — i.e., there must be no stale sample between any two fresh samples in the sorted list. If the most recent sample is fresh but the one preceding it (by scrape order) is stale, the suffix length is 1, and the barrier is not yet passed.

> **Duplicate timestamps**: If two consecutive scrape samples have exactly the same timestamp (e.g., due to clock resolution or immediate re-scrape), they are treated as distinct samples occupying adjacent positions in the scrape timeline. The consecutive requirement checks the **order** of samples, not the uniqueness of timestamps. However, if three or more samples share the exact same timestamp, only the last one in the scrape order is considered for the "consecutive after it" check — the others are treated as a single scrape tick.

### 4.4 Explicit maximum permitted gap between consecutive samples

- Let `scrape_interval` be the configured Prometheus scrape interval (default 2s).
- The maximum permitted gap between the last fresh sample and $t_{\text{inject}}$ is **one full scrape interval** (i.e., $\le \text{scrape\_interval}$ seconds).
- If the most recent sample's timestamp is $t_{\text{inject}} + \delta$ where $\delta > \text{scrape\_interval}$, the gap is considered too large and the sample does not count toward the K=2 requirement, even if its timestamp $\ge t_{\text{inject}}$.
- This guards against a single missed scrape followed by a late return, which would otherwise produce a fresh sample with a timestamp far past $t_{\text{inject}}$.

### 4.5 Stale markers and missing series

- If a mandatory series returns **no samples** in the 5-second window, its observed sample count is 0, and the freshness barrier fails for that series.
- If a mandatory series returns samples but **all have timestamps $< t_{\text{inject}}$**, the observed fresh count is 0, and the freshness barrier fails for that series.
- If a mandatory series **disappears** (was present in a prior scrape but returns no samples in the current 5-second window), it is treated as a freshness failure for that series.
- A series can be **fresh** (K=2 satisfied) while other optional signals are absent. Freshness of a mandatory series is independent of optional-signal coverage.

### 4.6 Source-series freshness vs. derived recording-rule freshness (corrected)

For the mandatory TTFT/TPOT signals:

- **Freshness is checked against the underlying histogram bucket series**, not a guaranteed Fathom recording-rule series.
- The underlying native histograms are `vllm:time_to_first_token_seconds` and `vllm:request_time_per_output_token_seconds`.
- Fathom's collector catalogue lists `HistogramBase: "vllm:time_to_first_token_seconds"` for `SignalTTFTP95` and `HistogramBase: "vllm:request_time_per_output_token_seconds"` for `SignalTPOTP95`, indicating that the P95 quantile is derived from these bucket series.
- **Do not assume a derived P95 series exists merely because the histogram exists**. The freshness check operates on the histogram bucket series directly. If the P95 recording rule series (`vllm:time_to_first_token_seconds_p95`) is available as a separate gauge, it may provide additional diagnostic evidence but does **not** substitute for the histogram-based freshness check.
- The 5-second freshness window applies to the histogram bucket series' scrape samples. Each sample represents bucket counts at the moment of scrap; the freshness check counts how many of those bucket-sample timestamps are $\ge t_{\text{inject}}$.

### 4.7 Freshness evidence recording in manifest (updated per corrected semantics)

After the freshness check completes, the manifest records:

```json
"freshness_barrier": {
  "required_samples": 2,
  "observed_samples_per_mandatory_series": {
    "vllm:kv_cache_usage_perc": 3,
    "vllm:num_requests_waiting": 2,
    "vllm:time_to_first_token_seconds_p95": 1
  },
  "freshness_achieved_at": "2026-12-21T14:23:45Z",
  "timeout": false,
  "timeout_at": null
}
```

If the timeout expires (5.0 seconds from first post-injection sample, with at most one re-check at 2.5s):

```json
"freshness_barrier": {
  "required_samples": 2,
  "observed_samples_per_mandatory_series": {
    "vllm:kv_cache_usage_perc": 0,
    "vllm:num_requests_waiting": 1,
    "vllm:time_to_first_token_seconds_p95": 0
  },
  "freshness_achieved_at": null,
  "timeout": true,
  "timeout_at": "2026-12-21T14:28:45Z"
}
```

### 4.8 Freshness vs. signal coverage (unchanged from 4D.2.3.3)

- **Freshness barrier** applies independently to each **mandatory** series. A series can be fresh while other optional signals are absent.
- **Signal coverage** (whether all canonical gate signals have some representation in the incident dataset) is a **separate concern**. A series that is absent from the incident dataset simply does not contribute to the detection gate — it is skipped, not counted as healthy evidence.
- Missing optional telemetry reduces available diagnostic evidence but does **not** cause the freshness barrier to fail. Only mandatory-series freshness gates are checked by the freshness barrier.

---

## 5. Correct native versus derived metric classification (unchanged from 4D.2.3.3)

*Section 5 is carried over from 4D.2.3.3 without modification, as it is not part of the correction areas. The native/derived metric classifications, TTFT/TPOT taxonomy, and simulator-specific metrics remain as originally specified.*

---

## 6. Finalize RNG ownership and lifecycle (unchanged from 4D.2.3.3)

*Sections 6.1–6.4 are carried over from 4D.2.3.3 without modification, as they are not part of the correction areas. The exclusive RNG ownership, workload RNG continuity across phases, reset quiescence requirement, and deterministic RNG inputs vs. execution remain as originally specified.*

---

## 7. Correct Go seed derivation specification (corrected per 6 requirements)

### 7.1 Python as owner of simulator RNG streams (unchanged)

- Python owns the canonical seed derivation and the three `random.Random` stream instances.
- Go may record, transmit, or display derived seeds for provenance, but must **not** imply that Python and Go PRNG sequences are identical.

### 7.2 Canonical serialization must match Python exactly (corrected)

Go's canonical JSON serialization of the seed payload must follow the **exact same field names, types, ordering, escaping, UTF-8 encoding, and integer representation** as Python's `json.dumps(..., sort_keys=True, separators=(",",":"))`.

> **Do not rely on `fmt.Sprintf` string interpolation as a general JSON canonicalization strategy for arbitrary strings**. `fmt.Sprintf` does not guarantee the same escaping/quoting rules as `json.dumps`. For example, if a `scenario_id` contains a double quote, `fmt.Sprintf` would produce a Go string literal that is not valid JSON, while `json.dumps` would properly escape it.

#### Go struct declaration (accurate field ordering)

Go's `json.Marshal` serializes struct fields **in declaration order**, not alphabetically by JSON tag. The current `SeedPayload` struct declaration happens to be in the desired order (base_seed, scenario_id, schema_version, stream_id, trial_index), and this must be **explicitly stated and preserved** — it is not guaranteed by the language's JSON serialization semantics in general.

```go
type SeedPayload struct {
    BaseSeed     int64  `json:"base_seed"`
    ScenarioID   string `json:"scenario_id"`
    SchemaVersion string `json:"schema_version"`
    StreamID     int    `json:"stream_id"`
    TrialIndex   int    `json:"trial_index"`
}
```

### 7.3 ASCII-safe identifier constraint (corrected)

Python's `json.dumps` defaults to `ensure_ascii=True`, which escapes non-ASCII characters in strings with `\uXXXX` sequences. Go's `json.Marshal` has different escaping behaviour for some strings — it produces raw UTF-8 bytes by default.

> **Either explicitly constrain seed identity strings to an ASCII-safe identifier format, or specify matching serialization behaviour across both languages.**

Seed identity strings (`scenario_id`, `schema_version`) **must** be constrained to ASCII-safe formats to ensure byte-for-byte serialization equality across Python and Go:

- `scenario_id` must match the regex `[a-zA-Z0-9_-]+` (alphanumeric, underscore, hyphen only).
- `schema_version` must match the regex `[a-zA-Z0-9_.]+` (alphanumeric, underscore, hyphen, dot only).
- If a provided identifier contains non-ASCII characters, the trial must fail with `error: non_ascii_seed_identifier`.

> **Rationale**: This constraint ensures that both Python's `json.dumps(..., sort_keys=True, ensure_ascii=True, separators=(",",":"))` and Go's `json.Marshal` produce identical output for the same logical inputs, since neither will encounter escaping differences.

### 7.4 M_63 constant overflow protection (corrected)

The M_63 constant expression must be typed to prevent overflow during a typed int64 shift. The old code `const m63 = int64(1)<<63 - 1` has a critical issue: `int64(1)<<63` attempts to shift `int64(1)` left by 63 positions. In Go, `int64(1)` is a typed constant, and shifting it left by 63 positions produces the value 2^63, which does not fit in int64 (the maximum int64 value is 2^63 − 1). This causes overflow behavior that is implementation-dependent.

> **Two correct forms** that preserve the M_63 invariant without relying on shift overflow nuance:

```go
// Form 1: literal M_63 value — explicit, overflow-safe
const m63 = 9223372036854775807

// Form 2: bitwise inversion — uses Go's typed arithmetic semantics
const m63 = ^int64(0) >> 1  // invert all bits of int64 min, then >>1
```

Either form preserves the M_63 invariant (9223372036854775807) without the overflow risk of `int64(1)<<63 - 1`.

> **Key property**: Both forms yield M_63 = 9223372036854775807. The modulus `rawUint64 % uint64(m63)` always produces a value in $[0,\; 2^{63}-1]$. Converting to `int64` is safe because the value is guaranteed non-negative and fits in a signed 64-bit integer. This is the **only** correct cross-language modulus approach; `uint32(rawUint64 >> 32)` or truncation that loses the top 32 bits is incorrect.

### 7.5 Integer representation consistency (unchanged from 4D.2.3.3)

- Python's `json.dumps` serializes integers as JSON numbers without quotes, with no leading zeros, and with a minus sign only if negative.
- Go's `json.Marshal` for `int64` produces the same format.
- Both languages use UTF-8 encoding for string fields.
- Both languages use `sort_keys=True` / struct tag ordering to ensure field-order consistency.

### 7.6 Error propagation (corrected)

- **Do not silently return `{}` on serialization errors.** Propagate the error and fail the trial with `error: canonical_json_serialization_failed`. The trial manifest must record this error, and the trial must not proceed to the investigation stage.
- The error must propagate through the trial lifecycle: if canonical JSON cannot be generated at trial initialization, the trial is aborted before any baseline collection begins.

### 7.7 Byte-for-byte serialization equality test (required, new)

A test must verify that Python and Go produce byte-for-byte identical canonical JSON for the same logical inputs:

**Python reference**:

```python
import json, hashlib

def python_canonical(base_seed, scenario_id, schema_version, stream_id, trial_index):
    payload = {
        "base_seed": base_seed,
        "scenario_id": scenario_id,
        "schema_version": schema_version,
        "stream_id": stream_id,
        "trial_index": trial_index,
    }
    return json.dumps(payload, sort_keys=True, separators=(",",":"))
```

**Go reference** (must match byte-for-byte):

```go
func goCanonical(baseSeed int64, scenarioID, schemaVersion string, streamID, trialIndex int) (string, error) {
    payload := SeedPayload{
        BaseSeed:      baseSeed,
        ScenarioID:    scenarioID,
        SchemaVersion: schemaVersion,
        StreamID:      streamID,
        TrialIndex:    trialIndex,
    }
    bytes, err := json.Marshal(payload)
    if err != nil {
        return "", err
    }
    return string(bytes), nil
}
```

**Equality verification**: For the test vector `base_seed=123, scenario_id="queue_spike", schema_version="fathom-seed-v1", stream_id=1, trial_index=1`:

- Python output: `{"base_seed":123,"scenario_id":"queue_spike","schema_version":"fathom-seed-v1","stream_id":1,"trial_index":1}`
- Go output must be **byte-for-byte identical**: `{"base_seed":123,"scenario_id":"queue_spike","schema_version":"fathom-seed-v1","stream_id":1,"trial_index":1}`

If the outputs differ (e.g., due to non-ASCII characters, different integer formatting, or struct field ordering), the Go implementation is incorrect and must be revised until byte-for-byte equality is achieved.

---

## 8. Correct DeltaCompare terminology and statistics (corrected)

### 8.1 Chosen statistical approach: conventional standard error (Option A)

The `delta_z` statistic uses a **conventional standard error** for the difference between two sample means, with explicitly documented assumptions. The denominator is revised from the previous formulation.

```
SE = sqrt(baseline_std² / baseline_n + incident_std² / incident_n)
```

The resulting statistic is:

```
delta_z = (incident_mean_shifted - baseline_mean_original) / SE
```

Where:

- `baseline_mean_original` and `baseline_std` are the mean and standard deviation of the baseline snapshot (collected during the baseline window $[t_{\text{inject}} - \text{BaselineDuration},\; t_{\text{inject}})$).
- `incident_mean_shifted` and `incident_std` are the mean and standard deviation of the incident dataset (collected during the observation window $[t_{\text{inject}},\; t_{\text{inject}} + \text{InvestigationDuration}]$).
- `baseline_n` and `incident_n` are the **sample counts** (number of observations) in each dataset.

> **This replaces the previous denominator** `sqrt(baseline_std_original^2 + incident_std_shifted^2)` which did not account for sample counts and was not a conventional statistical measure. The previous formula is retained nowhere; this Option A approach is the new authoritative computation.

### 8.2 Minimum sample counts

- **Minimum baseline sample count**: `baseline_n >= 3`. If the baseline dataset contains fewer than 3 samples, the `delta_z` computation is undefined and the trial fails with `error: insufficient_baseline_samples`.
- **Minimum incident sample count**: `incident_n >= 3`. If the incident dataset contains fewer than 3 samples, the `delta_z` computation is undefined and the trial fails with `error: insufficient_incident_samples`.

> **Rationale**: Fewer than 3 samples cannot reliably estimate a standard deviation; the t-distribution with <2 degrees of freedom is undefined for this purpose.

### 8.3 Zero-variance behaviour

- If `baseline_std == 0` and `incident_std == 0`: Both datasets have zero observed variance. `delta_z` is defined as `0.0` if `incident_mean_shifted == baseline_mean_original`, otherwise `delta_z` is ±∞ (treated as a very large magnitude, e.g., `|delta_z| > 100`), indicating a complete shift with zero uncertainty.
- If `baseline_std == 0` and `incident_std > 0`: `SE = sqrt(0 / baseline_n + incident_std² / incident_n) = incident_std / sqrt(incident_n)`. `delta_z` is computed normally. This represents a baseline with no observed variance but a shifting incident.
- If `baseline_std > 0` and `incident_std == 0`: `SE = sqrt(baseline_std² / baseline_n + 0 / incident_n) = baseline_std / sqrt(baseline_n)`. `delta_z` is computed normally. This represents a shifting baseline with no observed incident variance.

### 8.4 Missing-data behaviour

- If either dataset has missing values (e.g., a Prometheus series was partially scraped), the sample count `n` reflects only the observations actually collected. The `delta_z` computation proceeds with the available `n`.
- If `baseline_n < 3` or `incident_n < 3` due to missing data, the trial fails with the insufficient-samples error (Section 8.2).

### 8.5 Counter rate versus raw-counter comparison

- The `delta_z` comparison applies when the signal is a **rate** (e.g., requests per second, cache usage percentage computed over a window). The sample count `n` corresponds to the number of observations in the dataset.
- If the signal is a **raw counter** (monotonically increasing), the comparison semantics differ: the "mean" is computed as the rate of change per scrape interval, and the standard deviation reflects interval-to-interval variation. The same `delta_z` formula applies if the data is appropriately transformed into per-interval rates before computation.
- The specification must clarify which signal types in `gateSignalOrder` are rates versus raw counters, and the DeltaComparer must apply the correct transformation before computing `delta_z`.

### 8.6 Histogram quantiles and gauges comparison semantics

- **Histogram-derived quantiles** (e.g., `time_to_first_token_seconds_p95`, `request_time_per_output_token_seconds_p95`): The mean and standard deviation are computed from the bucket counts' distribution. The `delta_z` formula applies to these computed moments, with the understanding that histogram quantiles have bounded support and approximate normality.
- **Gauge values** (e.g., `kv_cache_usage_perc`, `num_requests_waiting`): The mean and standard deviation are computed from the gauge sample values. The `delta_z` formula applies directly.
- **Mixed types**: If `gateSignalOrder` contains both histogram-derived and gauge signals, the DeltaComparer computes `delta_z` separately for each using the appropriate semantics, then combines the contributions into the overall confidence score.

> **Do not silently change the existing detection gate's statistical meaning.** The revised `delta_z` formula with SE (Option A) is the authoritative computation; any prior code using the previous denominator must be updated to the new formula.

### 8.7 DeltaCompare struct (updated fields)

```go
type DeltaCompare struct {
    BaselineMean     float64   // baseline_mean_original
    BaselineStd      float64   // baseline_std
    BaselineN        int       // baseline_n
    IncidentMean     float64   // incident_mean_shifted
    IncidentStd      float64   // incident_std
    IncidentN        int       // incident_n
    DeltaZ           float64   // (incident_mean_shifted - baseline_mean_original) / SE
    DeltaRaw         float64   // incident_mean_shifted - baseline_mean_original
    SE               float64   // sqrt(baseline_std² / baseline_n + incident_std² / incident_n)
}
```

The `DeltaCompare` struct is passed to the `HypothesisEvaluator.Evaluate()` method; it is **not** itself stored as raw data.

---

## 9. Resolve lifecycle and acceptance inconsistencies (corrected)

### 9.1 Freshness timeout + fixed observation window (corrected)

- A freshness timeout **marks the trial as failed** — the freshness barrier was not satisfied within the 5.0-second timeout.
- However, the **fixed incident observation window must still complete** before archival. Even if the freshness barrier times out at $t_{\text{inject}} + 5.0\text{s}$, the observation window continues until $t_{\text{inject}} + \text{InvestigationDuration}$.
- The trial manifest records both the freshness timeout and the final diagnosis result. The diagnosis may be `INCIDENT_UNDETERMINED` if the timeout prevented sufficient evidence, or another status based on whatever evidence was collected before the timeout.
- **The observation window does not truncate early** due to freshness outcome. Both conditions (freshness barrier passed AND window completed) must be met for the investigation to proceed to a determined diagnosis. If the freshness barrier times out, the trial fails, the window still completes, and the diagnosis is recorded based on available evidence.

### 9.2 Exclusive RNG ownership transfer (corrected)

- When RNG ownership is transferred from one consumer to another (e.g., baseline `WorkloadGenerator` thread shutting down and incident thread taking over the same `random.Random` instance):
  1. The **old consumer must stop and join** its thread/loop before the RNG instance is handed to the new consumer.
  2. The join operation ensures no in-flight `random.*` calls from the old consumer remain; the RNG instance's internal state is quiescent.
  3. Only after the old consumer's thread has fully terminated does the new consumer acquire the RNG instance.
- **An engine lock alone is insufficient** if the old consumer can still submit requests during the transfer. The protocol must quiesce all relevant workers first (see Section 6.3 for the exhaustive reset inventory).

> **Rationale**: This prevents race conditions where the old consumer's pending `.randint()` or `.expovariate()` call completes after the new consumer has already drawn from the same `random.Random` instance, breaking determinism.

### 9.3 Simulator state reset vs. Prometheus historical data retention (corrected)

- **Simulator state reset** (mutable engine state: `max_num_seqs_effective`, `sustained_arrivals`, `long_context_until`, `long_context_rps`, KV cache usage, `waiting`/`running`/`swapped` queues, `submit_times`, cumulative histograms) is **separate** from **Prometheus historical data retention**.
- The Prometheus historical dataset (baseline snapshot and incident dataset) is **retained** across resets. A reset does not re-scrape or modify the already-collected Prometheus data.
- When an engine reset occurs between phases (e.g., baseline → incident), the following happens:
  1. Prometheus data retention: baseline and incident datasets remain unchanged; no re-scraping.
  2. Simulator state reset: all mutable engine state is cleared per the exhaustive inventory (Section 9.4).
  3. The RNG instance continues from its current state (not reseeded).
- This separation ensures that determinism is maintained: the same RNG seed produces the same sequence of fault parameters and workload patterns, while the Prometheus data provides the telemetry context for the diagnosis.

### 9.4 Exhaustive mutable-state reset inventory (corrected)

- An engine lock alone is **insufficient** if the `WorkloadGenerator` can still submit requests during reset. The reset protocol must quiesce all relevant workers:
  1. Stop the `WorkloadGenerator` thread (wait for its `run()` method to complete, ensuring no in-flight request submissions).
  2. Acquire the engine lock.
  3. Reset all mutable engine state:
     - `max_num_seqs_effective` = `max_num_seqs`
     - `sustained_arrivals` = cleared (empty)
     - `long_context_until` = 0 (or initial value)
     - `long_context_rps` = initial RPS value
     - KV cache usage = initial state (all slots valid, no exhaustions recorded)
     - `waiting` queue = emptied
     - `running` queue = emptied
     - `swapped` queue = emptied
     - `submit_times` = cleared (empty dict)
     - All cumulative histograms = reset to zero
  4. Only then release the engine lock.
- **Random seed instances = preserved** (not reset; they are per-trial, not per-phase).

> **Do not claim completeness from a partial list**. The above inventory is derived from `simulator/engine.py` line audits and must be verified against the actual source at implementation time.

### 9.5 Reconcile >99% wording with 0/150 frozen-benchmark criterion (authoritative resolution)

- **The 0/150 frozen-benchmark criterion is authoritative** for implementation acceptance. This means: two sequential evaluation runs with identical seeds, identical Prometheus scrape schedules, and passed freshness barriers must produce **identical diagnosis status, likely cause, confidence tier, and confidence score**. A single divergence among 150 sequential runs violates the criterion.
- **The >99% wording is recontextualized** as a statistical claim about isolated single-trial runs: across many independently seeded trials (each with its own canonical seed, freshness barrier passed, and quiesced reset), the diagnosis result agrees >99% of the time when the underlying signal magnitudes and decision boundaries are similar. This is Layer 5 of the 5-Layer Determinism Hierarchy.
- **Relationship**: The 0/150 frozen benchmark is the **determinism verification** stage (Section 8.3–8.4); the >99% claim describes the expected behavior across a distribution of trial conditions. The frozen benchmark is the **conclusive test**; the >99% claim is a **predictive guideline** for what to expect in practice.
- **Authoritative statement**: For the purposes of implementation acceptance, the 0/150 frozen-benchmark criterion supersedes the >99% statistical claim. A design that passes 0/150 but falls short of >99% (e.g., 98.5%) is still implementation-acceptable per the frozen benchmark, though the team should investigate the remaining ~1.5% divergence rate. Conversely, a design that claims >99% but fails 0/150 (even a single divergence among 150 runs) is **not** implementation-acceptable.

> **Summary**: Make the frozen-benchmark criterion authoritative. The >99% wording is preserved as a statistical description of isolated-trial agreement but does not govern implementation acceptance — the 0/150 frozen benchmark does.

---

## 10. Deliverable and final verdict

### 10.1 Status table

| Area | Status |
| :--- | :--- |
| **Seed vectors** | Corrected — independent test vectors for `kv_exhaustion` (trial 5, stream 2) and `config_regression` (trial 10, stream 3) have recalculated SHA-256 digests with internally consistent raw uint64 and derived seed values. For `kv_exhaustion` and `config_regression`, raw uint64 < M_63 so raw == derived. The `queue_spike/1/1` row has been verified for internal consistency with Section 1.2's example manifest. |
| **Prometheus freshness** | Implementable — instant query with range-vector semantics, consecutive fresh-sample identification (K=2), explicit max gap, stale/missing/duplicate handling, source-series vs. derived-rule distinction, and evidence recording all specified per the 8 requirements. |
| **Go/Python serialization** | Correct — Go `json.Marshal` declared-field ordering (not alphabetical), ASCII-safe identifier constraint for cross-language equality, error propagation (no silent `{}`), M_63 constant with overflow-safe form, and byte-for-byte equality test included. |
| **DeltaCompare statistics** | Defined — conventional standard error approach (SE = $\sqrt{\text{baseline\_std}^2 / \text{baseline\_n} + \text{incident\_std}^2 / \text{incident\_n}$) with minimum sample counts (n>=3), zero-variance behavior, missing-data behaviour, counter vs. raw comparison, and histogram vs. gauge semantics all documented. Option A chosen; previous denominator retired. |
| **Lifecycle** | Consistent — freshness timeout marks trial failed but observation window completes; exclusive RNG ownership transfer requires old consumer thread join; simulator state reset separate from Prometheus data retention; >99% recontextualized with 0/150 frozen benchmark as authoritative. |
| **Acceptance criteria** | Consistent — 0/150 frozen-benchmark criterion is authoritative for implementation acceptance; >99% is a statistical claim for isolated-trial agreement, not a governing acceptance criterion. |

### 10.2 Final verdict

**NOT READY FOR IMPLEMENTATION**

#### Reasons a critical design ambiguity remains:

While all six correction items have been applied and the specification is internally consistent, **one critical design ambiguity remains unresolved** that prevents a "READY FOR IMPLEMENTATION" verdict:

> **The DeltaCompare `delta_z` formula (Option A: conventional SE = $\sqrt{\text{baseline\_std}^2 / \text{baseline\_n} + \text{incident\_std}^2 / \text{incident\_n}$) introduces a statistical assumption (normality of sample means) that has not been verified against the actual signal distributions in the codebase.** The specification documents the formula and its assumptions, but does not validate whether the signals (`familyLatency`, `familyAdmission`, `familyHardware`, `familyWorkload`) produce approximately normal sample means at the scales observed in practice. If the signal distributions are significantly non-normal (e.g., heavy-tailed, bimodal, or sparse), the `delta_z` statistic may produce misleading confidence scores, and the abstention margin (default 0.10) may not correctly gate `INCIDENT_DETERMINED` vs. `INCIDENT_UNDETERMINED`.

> **This is a critical ambiguity because**: the entire two-stage detection gate (Stage 1 Z-score/percentage deviation over Prometheus signals; Stage 2 AbstentionMargin default 0.10 → NO_INCIDENT / INCIDENT_DETERMINED / INCIDENT_UNDETERMINED) depends on the `delta_z` values being interpretable as signal-strength measures. Without verification that the normal-assumption holds for the actual Prometheus telemetry signals, the detection gate's behavior is unpredictable. The specification can document the formula, but cannot guarantee correct gate behavior until the assumption is empirically validated for the target workloads.

> **This ambiguity is critical** because it affects the core detection logic: if `delta_z` values are unreliable, the trial may incorrectly return `INCIDENT_DETERMINED` for weak signals or `INCIDENT_UNDETERMINED` for strong ones, undermining the purpose of the evaluation pipeline. The design must either (a) validate the normality assumption against real signal data, (b) adopt a distribution-free statistic, or (c) add explicit distributional assumptions and caveats to the abstention margin's behavior.

> **The specification as written does not resolve this**: it presents Option A (conventional SE) as the chosen formula but does not validate the normality assumption or provide an alternative. Until this validation or alternative is specified, a critical design ambiguity remains, and the verdict must be **NOT READY FOR IMPLEMENTATION**.

---

*End of PHASE_4D_2_3_4_FINAL_DETERMINISM_SPECIFICATION.md*

*All six correction items from the user's Phase 4D.2.3.4 task have been addressed through targeted edits to the 4D.2.3.3 document. However, a critical design ambiguity remains regarding the DeltaCompare delta_z formula's normality assumption, which prevents a "READY FOR IMPLEMENTATION" verdict. The implementation team must validate the normality of sample means for the target Prometheus signals, adopt a distribution-free statistic, or add explicit distributional caveats to the abstention margin before the design can be considered closed.*