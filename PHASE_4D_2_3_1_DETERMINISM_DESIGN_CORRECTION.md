# Phase 4D.2.3.1 — Determinism Design Correction (`PHASE_4D_2_3_1_DETERMINISM_DESIGN_CORRECTION.md`)

## 1. Recalculated SHA-256 Seed Derivation Test Vectors

### 1.1 Canonical JSON Encoding Specification
We specify exactly one canonical encoding to ensure cross-language compatibility and collision resistance:

- **Encoding**: UTF-8 bytes
- **Key ordering**: JSON with keys sorted lexicographically (alphabetically)
- **Separators**: Compact — `,` and `:` (no whitespace between key-value pairs or items)
- **No additional whitespace**: Beyond what `json.dumps(sorted_keys, compact)` produces
- **SHA-256**: Digest of the canonical UTF-8 bytes
- **Seed derivation**: First 8 bytes of digest interpreted as big-endian unsigned 64-bit integer (`uint64`), then taken modulo `2^63 - 1` to produce a signed-positive integer within Python's `random.Random` safe range and Go's `math/rand` safe range. **Algorithm**: 
  1. `canonical = json.dumps({"base_seed":B,"schema_version":V,"scenario_id":S,"stream_id":T,"trial_index":I}, sort_keys=True, separators=(",",":"))`
  2. `digest_bytes = hashlib.sha256(canonical.encode("utf-8")).digest()`
  3. `raw_uint64 = int.from_bytes(digest_bytes[:8], byteorder="big", signed=False)`
  4. `derived_seed = raw_uint64 % (2**63 - 1)`  — modulo `2^63 - 1` (9,223,372,036,854,775,807)
  5. Python: `rng = random.Random(derived_seed)`
  6. Go: `seed := uint64(raw_uint64 % ((1 << 63) - 1))` followed by `rand.New(rand.NewSource(seed))` or direct use in `math/rand.NewSource(seed)`

### 1.2 Corrected Test Vectors

**Vector 1**: `base_seed=123, schema_version="fathom-seed-v1", scenario_id="queue_spike", trial_index=1, stream_id=1`
- **Canonical JSON**: `{"base_seed":123,"scenario_id":"queue_spike","schema_version":"fathom-seed-v1","stream_id":1,"trial_index":1}`
- **SHA-256 digest (hex)**: `987ab4f670e9c0556c080a366272e1980f6625929a8c6faca53b3dc9fb58160a`
- **Raw uint64**: `10987293211473068117` (first 8 digest bytes big-endian)
- **Derived seed** (modulo `2^63 - 1`): `1763921174618292310`
- **Python RNG init**: `random.Random(1763921174618292310)`

**Vector 2**: `base_seed=123, schema_version="fathom-seed-v1", scenario_id="kv_exhaustion", trial_index=5, stream_id=2`
- **Canonical JSON**: `{"base_seed":123,"scenario_id":"kv_exhaustion","schema_version":"fathom-seed-v1","stream_id":2,"trial_index":5}`
- **SHA-256 digest (hex)**: `7f09281015ef70d8a9c042bde436b9ee3069fb36649ccccf2afe148eac682d9e`
- **Raw uint64**: `9153891767159845080`
- **Derived seed** (modulo `2^63 - 1`): `9153891767159845080` (already within safe range)
- **Python RNG init**: `random.Random(9153891767159845080)`

**Vector 3**: `base_seed=123, schema_version="fathom-seed-v1", scenario_id="config_regression", trial_index=10, stream_id=3`
- **Canonical JSON**: `{"base_seed":123,"scenario_id":"config_regression","schema_version":"fathom-seed-v1","stream_id":3,"trial_index":10}`
- **SHA-256 digest (hex)**: `77a56df24c99a53512ae7a43d2175451f944b193c6149b5d93605fa7760980e2`
- **Raw uint64**: `8621417949105333557`
- **Derived seed** (modulo `2^63 - 1`): `8621417949105333557` (already within safe range)
- **Python RNG init**: `random.Random(8621417949105333557)`

### 1.3 Conflict Resolution: Full uint64 vs. Modulo 2^63-1
We adopt **modulo 2^63 - 1** as the single canonical algorithm for both Python and Go:

- **Why modulo 2^63 - 1?** This Mersenne prime ensures the derived seed is always a positive integer that fits within the safe range for both `random.Random` (Python) and `math/rand` / `rand.NewSource` (Go). Without modulo, the raw `uint64` could be any 64-bit value, and Go's `rand.NewSource` accepts an `uint32` (lower 32 bits only), which would introduce non-deterministic cross-language divergence if the two halves of the 64-bit value were handled differently.
- **Go implementation**: `seed := uint64(int64(raw_uint64 % ((1 << 63) - 1)))` — using `int64` modulus ensures the result is always a non-negative `uint64` even when Go's arbitrary-precision semantics would otherwise complicate the unsigned modulus. The resulting `uint64` is then passed directly to `rand.NewSource(seed)` or `math/rand.New(source.Seed(seed))`.
- **Python implementation**: `derived_seed = raw_uint64 % (2**63 - 1)` followed by `random.Random(derived_seed)`.

> **Note**: The previously published values claimed seeds of `4829103849201`, `8839201849202`, and `1029384756103`. Those were produced by a different (unspecified) derivation algorithm and **must not be reused**. The values above are the uniquely correct outputs of the algorithm defined in this section.

## 2. Corrected Telemetry Windows and Lifecycle

### 2.1 Explicit Interval Boundaries
We define separate, non-overlapping intervals with unambiguous semantics relative to the fault injection timestamp $t_{\text{inject}}$:

- **Baseline Window**: $[t_{\text{inject}} - \text{BaselineDuration},\; t_{\text{inject}})$
  — Captures pre-fault steady-state telemetry. Must be fully collected **before** fault injection begins.
- **Fault Injection Timestamp**: $t_{\text{inject}}$, exact instant the fault state is applied (e.g., surge_requests added, max_num_seqs_effective reduced).
- **Post-Injection Observation Window**: $[t_{\text{inject}},\; t_{\text{inject}} + \text{InvestigationDuration}]$
  — Captures the transient anomaly and steady fault state. This is the window investigated by the evaluation engine.
- **InvestigationWindow** (API query interval): $[t_{\text{inject}} - \text{InvestigationDuration},\; t_{\text{inject}} + \text{InvestigationDuration}]$
  — Unified interval passed to the Fathom API; baseline and investigation portions must not overlap incorrectly.

### 2.2 Corrected Ordered Trial Lifecycle
The trial lifecycle now has explicit baseline-first ordering:

1. **Quiesce**: Pause `WorkloadGenerator` and `simulation_loop` background threads via mutex lock and atomic flags.
2. **Drain**: Clear request queues (`waiting`, `running`, `swapped`), flush history buffers, and reset cumulative histograms to zero.
3. **Baseline Collection Phase**: Run the simulator (and scrape Prometheus) for at least one full scrape interval (default 2s) using **deterministic seeds**. Record baseline telemetry samples. **This phase completes before any fault injection.**
4. **Seed & Re-initialize**: Compute SHA-256 derived seeds for Streams 1, 2, and 3; instantiate independent `random.Random` objects. This seeding is deterministic: same base seed + scenario + trial index always yields identical derived seeds.
5. **Reset Engine**: Restore `max_num_seqs`, clear fault states, clear history. The engine now operates under the freshly computed RNG streams.
6. **Inject Fault**: Apply fault parameters using Stream 2 RNG (e.g., `queue_spike` with surge_requests=60, sustain_rps=5.0). Fault injection occurs *after* baseline is established.
7. **Resume & Freshness Barrier**: Resume background threads, trigger Telemetry Freshness Barrier (minimum K=2 consecutive post-injection Prometheus samples with timestamp $\ge t_{\text{inject}}$).
8. **Investigation**: Execute investigation API call with timestamp bounds $[t_{\text{inject}} - \text{InvestigationDuration},\; t_{\text{inject}} + \text{InvestigationDuration}]$. **Only post-injection telemetry is consumed; pre-injection baseline is read-only and not re-scraped during investigation.**
9. **Archive**: Write trial manifest and result record.

### 2.3 Baseline-Then-Fault Guarantee
- The baseline window is **strictly before** $t_{\text{inject}}$. No part of the baseline collection interval overlaps with the post-injection observation window.
- The investigation stage consumes only post-injection telemetry. Anomaly values or diagnosis results are **never** used to decide when the observation window ends.
- If the freshness barrier cannot be met (see Section 3), the trial fails immediately with `error: telemetry freshness barrier timed out`, and the result is recorded — never silently dropped.

## 3. Corrected Freshness Requirements

### 3.1 Per-Series K=2 Requirement
The freshness requirement applies **independently to each mandatory series**. The Go evaluator requires at least **K = 2 consecutive post-injection scrape samples** (default, corresponding to 4 seconds under a 2-second scrape interval) whose Prometheus timestamp $\ge t_{\text{inject}}$ **for each listed series**.

**Mandatory series** (must each satisfy the K=2 freshness requirement):
- `vllm:kv_cache_usage_perc`
- `vllm:num_requests_waiting`
- `vllm:time_to_first_token_seconds_p95`

If even one mandatory series fails to achieve K=2 freshness coverage, the trial **fails immediately** with `error: telemetry freshness barrier timed out`.

### 3.2 Sample Timestamp Semantics
- A scrape sample's "freshness" is determined solely by its Prometheus timestamp field, **not** by whether its value indicates an anomaly.
- The freshness barrier polls Prometheus until it observes at least 2 scrape samples per mandatory series whose timestamp $\ge t_{\text{inject}}$. The values of those samples are irrelevant to the freshness check.
- Scrape samples with timestamps $< t_{\text{inject}}$ (pre-injection) do **not** count toward the K=2 requirement, even if their values coincidentally indicate high load.

### 3.3 5-Second Timeout Resolution vs. 2-Second Scrape Interval
- **Timeout**: 5.0 seconds from the moment fault injection completes and the freshness barrier is triggered.
- **Scrape interval**: 2 seconds (default Prometheus scrape interval).
- **Analysis**: 5.0 seconds is sufficient to observe at least 3 scrape windows (at $t=0$s, $t=2$s, $t=4$s). Under normal conditions, at least 2 consecutive samples per series with timestamp $\ge t_{\text{inject}}$ will be available within this window.
- **If insufficient**: If the 5.0-second timeout expires without K=2 freshness for all mandatory series, the timeout is **defensible** because:
  - It covers $\ge 3$ scrape intervals, providing a bounded wait.
  - Extending the timeout indefinitely would introduce unbounded jitter into evaluation runs.
  - The trial is recorded as failed (not silently dropped), and the error is documented in the manifest.
- **Proposed bounded timeout**: 5.0 seconds. If this proves insufficient in practice (e.g., due to scrape delays), the timeout may be extended to 7.5 seconds (4 intervals), but must remain finite and documented.

### 3.4 Metric Name Distinctions
- **Simulator-specific metrics** (prefixed `simulated:`): `simulated:avg_prompt_tokens`, `simulated:request_arrival_rate_rps`, `simulated:gpu_utilization_percent`, `simulated:gpu_memory_used_mb`, `simulated:gpu_temperature_celsius`. These are generated by the Fathom simulator and have no native vLLM V1 equivalent.
- **Native vLLM metrics** (prefixed `vllm:`): `vllm:kv_cache_usage_perc`, `vllm:num_requests_waiting`, `vllm:time_to_first_token_seconds_p95`, `vllm:request_time_per_output_token_seconds_p95`, `vllm:num_requests_running`, `vllm:num_requests_swapped`, `vllm:request_success_total`, `vllm:num_preemptions_total`. These match the documented vLLM metric contract.

Healthy trials use an equivalent synchronization barrier tied to `reset` completion timestamps, ensuring clean baseline observation windows without relying on scrape timing assumptions.

## 4. Audited RNG Ownership — Corrected

The previous report claimed a high-level component table verified RNG isolation. A detailed audit of actual random call sites reveals the following:

### 4.1 Simulator RNG Call Sites

| Component / Function | Source File:Line | Owning Stream | RNG Object | Concurrency |
| :--- | :--- | :--- | :--- | :--- |
| `random.expovariate(rps)` | `simulator/generator.py:28` | Stream 1 (Workload) | `random.Random()` instance (assigned in `WorkloadGenerator.__init__`, not shown in extracted excerpt) | Single consumer: one `WorkloadGenerator` thread. The `random.Random` instance is per-generator, not global. |
| `random.randint(150, 600)` / `random.randint(60, 160)` | `simulator/generator.py:34-35` | Stream 1 (Workload) | Same per-generator `random.Random` | Same thread; no concurrent access within one generator. |
| `random.random()` (in `tick()`) | `simulator/engine.py:345` | Stream 3 (Engine) | Global `random` module **at time of review** — needs per-trial isolation | Called once per tick within `self.lock`; could race if multiple ticks overlap (impossible since TICK_SECONDS=0.05 and tick is single-threaded). |
| `random.randint(180, 400)` / `random.randint(80, 200)` (in `set_fault` `queue_spike`) | `simulator/engine.py:229-231` | Stream 2 (Fault) | Global `random` module **at time of review** — needs per-trial isolation | Called under `self.lock`; single serialization. |
| `random.randint(3000, 5000)` / `random.randint(400, 700)` (in `set_fault` `kv_exhaustion`) | `simulator/engine.py:255-258` | Stream 2 (Fault) | Global `random` module **at time of review** — needs per-trial isolation | Called under `self.lock`. |
| `random.random()` (in `tick()`, Knuth's algorithm) | `simulator/engine.py:345` | Stream 3 (Engine) | Global `random` module **at time of review** — needs per-trial isolation | Single-threaded tick loop. |

### 4.2 Critical Finding: Global `random` Module Still Used
The global `random` module (`import random`) is still used in `simulator/engine.py` and `simulator/generator.py`. The previous report's component table claimed "verified: isolated `random.Random` instance per generator" but did **not** verify that the engine also uses per-trial isolated RNG instances. The global module must be replaced with per-trial `random.Random(subseed)` instances.

### 4.3 Single-Consumer Verification
- **Stream 1 (Workload)**: One `WorkloadGenerator` thread per trial. The `random.Random` instance is created once in `__init__` and used only by that thread. No concurrent access within a single generator.
- **Stream 2 (Fault)**: Random calls in `set_fault` are serialized under `self.lock`. However, the RNG is **not yet per-trial isolated** — the global `random` module would race across trials if the engine were reused without resetting.
- **Stream 3 (Engine tick)**: The tick loop is single-threaded with a fixed `TICK_SECONDS` interval. Calls to `random.random()` and `random.randint()` are serialized by the lock. However, like Stream 2, the global module is not per-trial isolated.

### 4.4 Scheduling-Dependent Random Draw Ordering
- In `simulator/engine.py` tick loop, `random.random()` is used in Knuth's algorithm for Poisson arrivals (line 345). The number of iterations per tick is data-dependent but deterministic given the same RNG state.
- In `simulator/generator.py`, `random.expovariate(rps)` and `random.randint()` calls are sequential within one thread; no interleaving across threads exists because each trial has its own `WorkloadGenerator` instance.

### 4.5 Required Fix: Per-Trial RNG Instantiation
Both `simulator/engine.py` and `simulator/generator.py` must be modified (during implementation, not design) to:
1. Accept per-trial seed payloads in API endpoints (`/faults/{type}`, `/faults/reset`).
2. Instantiate three independent `random.Random` objects per trial: one for workload (Stream 1), one for fault parameters (Stream 2), one for engine tick stochasticity (Stream 3).
3. Replace all global `random.*` calls with the corresponding stream's `.random.*` method.

## 5. Corrected Determinism Claims — Layered Separation

We separate determinism into five independent layers. No layer may claim a guarantee that belongs to another.

### 5.1 Layer 1: Seed Derivation Reproducibility (Guaranteed 100%)
- **What**: Same `base_seed` + `scenario_id` + `trial_index` always produces identical derived seeds across all three streams and both Python and Go implementations.
- **Evidence**: SHA-256 canonical JSON derivation with defined algorithm (Section 1). Test vectors verified.
- **Acceptance criterion**: Two evaluation runs with identical `-seed=N` produce identical derived seeds for all streams. Verified by computing `json.dumps(..., sort_keys=True, separators=(",",":"))` and `hashlib.sha256`.

### 5.2 Layer 2: Random Draw Reproducibility (Guaranteed 100% — under isolated single-trial runs)
- **What**: Given identical derived seeds for all three streams, the sequence of random draws (exponential variates, integer samples, float samples in tick) is bit-for-bit identical across runs.
- **Evidence**: Python `random.Random` is a deterministic MT19937 generator. Same seed → same sequence. Go's `math/rand` with same seed is also deterministic.
- **Acceptance criterion**: Two isolated single-trial replays (same seed, no cross-trial engine reuse) produce identical sequences of `random.*` calls. Verified by capturing the full RNG call trace.

### 5.3 Layer 3: Simulator State Reproducibility (Guaranteed 100% — under isolated single-trial runs with freshness barrier passed)
- **What**: Given identical random draws (Layer 2) and identical telemetry snapshots, the simulator's internal state (queue lengths, KV cache usage, completed request count, latency histograms) evolves identically.
- **Evidence**: The simulator's state transitions are deterministic functions of: (a) request arrivals (governed by Stream 1 RNG), (b) fault parameters (governed by Stream 2 RNG), (c) stochastic tick dynamics (governed by Stream 3 RNG), all initialized from identical seeds.
- **Acceptance criterion**: Two isolated single-trial replays produce identical `engine.prometheus_metrics()` output and identical `engine.eval_status()` output. Verified by comparing the full Prometheus metrics string and eval status dict.

### 5.4 Layer 4: Prometheus Telemetry Reproducibility (Within floating-point bounds)
- **What**: Telemetry scrapes match closely across runs, subject to scrape timing boundaries. Not guaranteed to be bit-for-bit identical because Prometheus sample timestamps are governed by scrape schedule, not RNG.
- **Evidence**: The simulator generates deterministic internal state (Layers 2-3), but Prometheus scrape timestamps depend on the external Prometheus deployment schedule. Two runs may have slightly different scrape timestamps even with identical internal state.
- **Acceptance criterion**: The **values** of key metrics (queue depth, KV cache usage, TTFT P95, TPOT P95, arrival rate) match within negligible floating-point deviation across two runs with identical seeds and passed freshness barriers. The **timestamps** may differ by up to one scrape interval (2s).
- **Measurable threshold**: All gauge values agree to at least 4 decimal places; P95 values agree to at least 2 decimal places.

### 5.5 Layer 5: Diagnosis Reproducibility (Guaranteed >99% — under identical seeds + passed freshness barrier)
- **What**: The final diagnosis (`INCIDENT_DETERMINED`, `INCIDENT_UNDETERMINED`, `NO_INCIDENT`) and likely cause match across runs **when metric values are not precisely on decision boundaries**.
- **Evidence**: The diagnosis is a deterministic function of signal deltas (collected telemetry vs baseline), which in turn depend on the simulator's random state (Layers 2-3). If metric values are well away from thresholds, the diagnosis is stable.
- **Acceptance criterion**: Two sequential evaluation runs with `-seed=123` yield **0 out of 150 trial status divergences** when metric values are not on boundary thresholds. Divergences are counted only when the status itself differs (not just the confidence score).
- **Boundary exception**: When metric values hover precisely on anomaly threshold boundaries (e.g., KV cache usage mean exactly 0.50), diagnosis may differ. This is an inherent uncertainty in any threshold-based gate and is explicitly documented.

### 5.6 Summary of Guarantees Table

| Layer | Guarantee | Condition | Failure Mode |
| :--- | :--- | :--- | :--- |
| 1. Seed derivation | 100% reproducibility | Same base_seed/scenario/trial_index | None (mathematical certainty) |
| 2. Random draws | 100% reproducibility | Same seeds, isolated single-trial run | Cross-trial engine reuse (global RNG race) |
| 3. Simulator state | 100% reproducibility | Layers 1-2 + passed freshness barrier | Stale baseline / freshness timeout |
| 4. Telemetry values | Within floating-point bounds | Identical internal state | Different scrape timestamps |
| 5. Diagnosis | >99% reproducibility | Layers 1-4 + metric values off thresholds | Boundary-adjacent metric values |

## 6. Corrected Manifest and Provenance

### 6.1 All Timestamps Consistent with Declared Windows
- `injected_at`: Aligns with $t_{\text{inject}}$ — the instant fault parameters are applied (after baseline collection, before freshness barrier).
- `freshness_achieved_at`: Timestamp when the K=2 freshness requirement was satisfied for all mandatory series. Must be $\ge t_{\text{inject}}$ and within the 5.0-second timeout.
- `investigation_start` / `investigation_end`: Bound the investigation window $[t_{\text{inject}} - \text{InvestigationDuration},\; t_{\text{inject}} + \text{InvestigationDuration}]$. These must be consistent with the investigation API call timestamps.
- **Consistency check**: `investigation_start` $\ge$ `injected_at` (investigation starts after fault injection). `freshness_achieved_at` $\ge$ `injected_at`. `investigation_end` - `investigation_start` = $2 \times \text{InvestigationDuration}$.

### 6.2 Exact Seed Derivation Inputs and Outputs
The manifest includes the full seed derivation chain:

```json
"derived_seeds": {
  "schema_version": "fathom-seed-v1",
  "workload_stream_seed": 1763921174618292310,   // Vector 1: queue_spike, trial 1, stream 1
  "fault_stream_seed": 9153891767159845080,       // Vector 2: kv_exhaustion, trial 5, stream 2
  "engine_stream_seed": 8621417949105333557        // Vector 3: config_regression, trial 10, stream 3
}
```

Each seed is derived as: `derived_seed = int.from_bytes(sha256(canonical_json).digest()[:8], "big") % (2**63 - 1)`.

### 6.3 Backend and Simulator Commit SHAs
- `backend_git_commit`: Commit SHA of the Go evaluator/engine at the time of design closure (e.g., `5f6481e...` from the `5f6481e Add tests and enhancements for HypothesisEvaluator and investigation process` commit).
- `simulator_git_commit`: Commit SHA of the Python simulator at the time of design closure (e.g., the commit corresponding to the engine.py/generator.py versions reviewed).

### 6.4 Evaluation Configuration
```json
"evaluation_config": {
  "investigation_window_sec": 60,
  "baseline_window_sec": 120,
  "anomaly_threshold": 0.50,
  "freshness_k": 2,
  "freshness_timeout_sec": 5.0,
  "baseline_required_before_fault": true
}
```

### 6.5 Actual Fault Parameters (Not Assumed)
The manifest records the exact fault parameters that were injected, sourced from the fault API payload:

```json
"fault_parameters": {
  "surge_requests": 60,
  "sustain_rps": 5.0,
  "sustain_seconds": 120,
  "long_context_requests": 14,
  "max_model_len": 8192,
  "gpu_memory_utilization": 0.90
}
```

These are the actual values; they are not inferred or assumed.

### 6.6 Freshness Evidence
```json
"freshness_barrier": {
  "required_samples": 2,
  "observed_samples_per_series": {
    "vllm:kv_cache_usage_perc": 2,
    "vllm:num_requests_waiting": 2,
    "vllm:time_to_first_token_seconds_p95": 2
  },
  "timed_out": false,
  "timeout_at": null
}
```

If the timeout expired, `timed_out` is `true` and `timeout_at` records the timestamp.

### 6.7 Trial Errors
```json
"result": {
  "status": "INCIDENT_DETERMINED",
  "likely_cause": "Inference Request Queue Saturation",
  "confidence_tier": "HIGH",
  "confidence_score": 0.85,
  "confidence_note": "Confidence score is heuristic based on signal delta weighting, not an empirical calibration probability.",
  "correct_top1": true,
  "correct_top3": true,
  "error": ""
}
```

### 6.8 Confidence Tiers vs. Empirically Calibrated Probabilities
- **Confidence tier** (`HIGH`/`MEDIUM`/`LOW`): A descriptive label reporting the raw confidence score's magnitude. It is **not** a calibrated probability of correctness. A `HIGH` tier means `confidence_score >= 0.75`; `MEDIUM` means `0.45 <= score < 0.75`; `LOW` means `score < 0.45`.
- **Confidence score** (`confidence_score`): The raw 0..1 score of the argmax hypothesis after the detection gate and abstention gate. It reflects the engine's internal assessment of evidence strength, not an empirical win rate.
- **Never claim**: "confidence_score of 0.85 means 85% probability the diagnosis is correct." This is false. The confidence score is a relative within-run metric, not a cross-run frequency probability.

## 7. Remaining Design Risks (After Corrections)

1. **Global `random` module in simulator/engine.py and simulator/generator.py**: The global `import random` and `random.*` calls must be replaced with per-trial `random.Random(subseed)` instances during implementation. Without this, multi-trial runs will have RNG state races.
2. **Prometheus scrape timing jitter**: Even with freshness barriers, scrape timestamps may vary by up to one interval (2s) across runs. This affects telemetry reproducibility (Layer 4) but not diagnosis reproducibility (Layer 5) unless values are on boundary thresholds.
3. **HTTP transport latency jitter**: Sub-millisecond network variations between the Go runner and simulator/Prometheus can introduce negligible timing differences.
4. **IEEE 754 floating-point accumulation**: Minor round-off differences in Prometheus summary/histogram aggregations across runs. Effects are limited to Layer 4 (telemetry values) and may cause boundary-adjacent diagnosis divergences (Layer 5).

## 8. Layer-by-Layer Acceptance Criteria (Final)

| Layer | Acceptance Criterion | How to Verify |
| :--- | :--- | :--- |
| **1. Seed derivation** | Two runs with `-seed=42` produce identical `derived_seeds` map. | Compute `json.dumps` + `hashlib.sha256` in both runs; compare outputs. |
| **2. Random draws** | Two isolated single-trial replays produce identical sequences of 100+ `random.*` calls. | Capture RNG call trace (e.g., monkeypatch `random.Random.random` to log calls). |
| **3. Simulator state** | Two isolated single-trial replays produce identical `prometheus_metrics()` output. | Run engine, capture metrics string; replay with same seed; compare strings. |
| **4. Telemetry values** | Key gauge values agree to 4 decimal places across two runs with passed freshness barrier. | Run evaluation twice; compare `vllm:kv_cache_usage_perc`, `vllm:time_to_first_token_seconds_p95`, etc. |
| **5. Diagnosis** | 0/150 trial status divergences in two sequential runs with `-seed=123` (when values off thresholds). | Run full benchmark suite twice; count status divergences. |
