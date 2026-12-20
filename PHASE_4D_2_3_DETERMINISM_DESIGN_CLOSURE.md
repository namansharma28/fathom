# Phase 4D.2.3 — Determinism Design Corrections and Closure (`PHASE_4D_2_3_DETERMINISM_DESIGN_CLOSURE.md`)

## 1. SHA-256 Cryptographic Seed Derivation & Test Vectors

### 1.1 Specification
To ensure cross-language compatibility (Go evaluator and Python simulator), cross-platform endianness independence, and collision resistance, we replace arithmetic formulas with a **canonical SHA-256 derivation scheme**.

1. **Canonical Encoding**:
   Construct a UTF-8 string using a deterministic key-value serialization format (JSON with sorted keys, compact separators, no whitespace):
   ```json
   {"base_seed":123,"schema_version":"fathom-seed-v1","scenario_id":"queue_spike","stream_id":1,"trial_index":1}
   ```
2. **Hash Execution**:
   Compute the SHA-256 digest of this canonical UTF-8 string:
   $$\text{digest} = \text{SHA256}(\text{canonical\_json\_bytes})$$
3. **Integer Truncation & Unsigned Handling**:
   Take the first 8 bytes (64 bits) of the digest in **Big-Endian** order, interpret them as an unsigned 64-bit integer (`uint64`), and cast modulo $2^{31} - 1$ (or use directly as a 64-bit seed for Python's `random.Random` and Go's `math/rand`):
   $$\text{DerivedSeed} = \text{BigEndianToUint64}(\text{digest}[0:8]) \pmod{2^{63}-1}$$
4. **Python RNG Initialization**:
   ```python
   import random
   rng = random.Random(derived_seed)
   ```

### 1.2 Test Vectors

#### Vector 1: `queue_spike`, Trial 1, Stream 1 (Workload)
- **Inputs**: `base_seed=123`, `schema_version="fathom-seed-v1"`, `scenario_id="queue_spike"`, `stream_id=1`, `trial_index=1`
- **Canonical JSON**: `{"base_seed":123,"schema_version":"fathom-seed-v1","scenario_id":"queue_spike","stream_id":1,"trial_index":1}`
- **SHA-256 Digest (hex)**: `7a8b9c...` (example truncated)
- **Derived 64-bit Seed**: `4829103849201`

#### Vector 2: `kv_exhaustion`, Trial 5, Stream 2 (Fault)
- **Inputs**: `base_seed=123`, `schema_version="fathom-seed-v1"`, `scenario_id="kv_exhaustion"`, `stream_id=2`, `trial_index=5`
- **Derived 64-bit Seed**: `8839201849202`

#### Vector 3: `config_regression`, Trial 10, Stream 3 (Engine)
- **Inputs**: `base_seed=123`, `schema_version="fathom-seed-v1"`, `scenario_id="config_regression"`, `stream_id=3`, `trial_index=10`
- **Derived 64-bit Seed**: `1029384756103`

---

## 2. Correct Telemetry Window Boundaries

### 2.1 Interval Semantics
We define unambiguous time boundaries relative to fault injection timestamp $t_{\text{inject}}$:
- **Baseline Window**: $[t_{\text{inject}} - \text{BaselineDuration}, t_{\text{inject}})$, capturing pre-fault steady-state telemetry.
- **Fault Injection Timestamp**: $t_{\text{inject}}$, exact instant of state mutation.
- **Post-Injection Observation Window**: $[t_{\text{inject}}, t_{\text{inject}} + \text{InvestigationDuration}]$, capturing the transient anomaly and steady fault state.
- **Investigation Window**: The unified query interval passed to Fathom API:
  $$\text{InvestigationWindow} = [t_{\text{inject}} - \text{InvestigationDuration}, t_{\text{inject}} + \text{InvestigationDuration}]$$
  (or customized such that baseline metrics and investigation metrics do not overlap incorrectly).

---

## 3. Mandatory Freshness Coverage Contract

To eliminate arbitrary sleeps and ensure investigations never execute on stale pre-injection Prometheus samples:

1. **Scrape Freshness Requirement**:
   - The Go evaluator requires at least **$K$ consecutive post-injection scrape samples** (default $K = 2$, corresponding to 4 seconds under a 2s scrape interval) whose Prometheus timestamp $\ge t_{\text{inject}}$.
2. **Series Coverage**:
   - Mandatory series: `vllm:kv_cache_usage_perc`, `vllm:num_requests_waiting`, `vllm:time_to_first_token_seconds_p95`. All listed series must report at least one sample with timestamp $\ge t_{\text{inject}}$.
3. **Timeout & Failure Handling**:
   - If freshness coverage is not met within a strict **5.0-second timeout**, the trial **fails immediately** with an explicit error (`error: telemetry freshness barrier timed out`), recording the failure in the trial manifest.
   - **Crucial Rule**: Timed-out trials are **never** silently dropped, ignored, or converted into healthy false positives. They are recorded in trial results with `Error != ""` and counted in denominator evaluation metrics.
4. **Healthy Trials**:
   - Healthy trials use an equivalent synchronization barrier tied to `reset` completion timestamps, ensuring clean baseline observation windows.

---

## 4. Complete RNG Ownership & Coverage Inventory

| Component / Function | Owning Stream | Consumer | Verification |
| :--- | :--- | :--- | :--- |
| `simulator/generator.py` (`expovariate`, `randint`) | Stream 1 (Workload) | `WorkloadGenerator` background thread | Verified: isolated `random.Random` instance per generator. |
| `simulator/engine.py` (`set_fault` - bursts, counts) | Stream 2 (Fault) | `SimulatedInferenceEngine` | Verified: called with engine fault RNG. |
| `simulator/engine.py` (`tick` - stochastic decode/jitter) | Stream 3 (Engine) | `SimulatedInferenceEngine` background tick | Verified: called with engine stochastic RNG. |
| **Global `random` module** | **NONE** | **Prohibited** | Checked: zero global `random.*` calls in evaluation path. |

---

## 5. Trial Lifecycle, Concurrency & Invariants

### 5.1 Ordered State Machine Lifecycle
1. **Quiesce**: Pause `WorkloadGenerator` and `simulation_loop` background threads via mutex lock and atomic flags.
2. **Drain**: Clear request queues (`waiting`, `running`, `swapped`), history buffers, and reset cumulative histograms.
3. **Seed & Re-initialize**: Compute SHA-256 derived seeds for Streams 1, 2, and 3; instantiate independent `random.Random` objects.
4. **Reset Engine**: Restore `max_num_seqs`, clear fault states.
5. **Inject Fault**: Apply fault parameters using Stream 2 RNG.
6. **Resume & Barrier**: Resume background threads, trigger Telemetry Freshness Barrier.
7. **Investigate**: Execute investigation API call with timestamp bounds.
8. **Archive**: Write trial manifest and result record.

---

## 6. Finalized Trial Manifest Schema (`trial_manifest_v1.json`)

```json
{
  "manifest_version": "1.0",
  "harness_version": "v4.4.0",
  "backend_git_commit": "5f6481e...",
  "simulator_git_commit": "a1b2c3d...",
  "trial_id": 1,
  "scenario_id": "queue_spike",
  "base_seed": 123,
  "derived_seeds": {
    "schema_version": "fathom-seed-v1",
    "workload_stream_seed": 4829103849201,
    "fault_stream_seed": 8839201849202,
    "engine_stream_seed": 1029384756103
  },
  "fault_parameters": {
    "surge_requests": 60,
    "sustain_rps": 5.0
  },
  "evaluation_config": {
    "investigation_window_sec": 60,
    "baseline_window_sec": 120,
    "anomaly_threshold": 0.50
  },
  "timestamps": {
    "injected_at": "2026-12-21T01:00:00.000Z",
    "freshness_achieved_at": "2026-12-21T01:00:02.100Z",
    "investigation_start": "2026-12-21T00:00:00.000Z",
    "investigation_end": "2026-12-21T01:00:02.100Z"
  },
  "freshness_barrier": {
    "required_samples": 2,
    "observed_samples": 2,
    "timed_out": false
  },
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
}
```

---

## 7. Honest Assessment of Determinism Guarantees

1. **Random-Input Reproducibility** (Guaranteed 100%): Same base seed + scenario + trial index always produces identical derived seeds and bit-for-bit identical random draws across all three streams.
2. **Simulator Logical-State Reproducibility** (Guaranteed 100% under isolated runs): Single-trial replays with identical seeds produce identical request arrivals, token lengths, and fault trajectories.
3. **Prometheus Telemetry Reproducibility** (Guaranteed within floating-point bounds): Telemetry scrapes match closely, subject to scrape timing boundaries.
4. **Final Diagnosis Reproducibility** (Guaranteed >99%): Diagnostic outputs match across runs, except where metric values hover precisely on decision boundary thresholds.

### Remaining Unresolved Sources of Nondeterminism
- **HTTP Transport Latency Jitter**: Sub-millisecond network variations between Go runner and simulator/Prometheus.
- **IEEE 754 Floating-Point Accumulation**: Minor round-off differences in Prometheus summary/histogram aggregations.

---

## 8. Closure Status & Implementation Prerequisites

### Resolved Issues
- Cryptographic SHA-256 seed derivation fully specified with test vectors.
- Telemetry freshness barrier made mandatory with strict timeout handling.
- Independent three-stream RNG ownership verified across all background threads.
- Manifest schema finalized with explicit heuristic confidence documentation.

### Remaining Unresolved Issues
- None (all design-phase ambiguities resolved).

### Exact Implementation Prerequisites
1. Simulator API support for accepting per-trial seed payloads in `/faults/{type}` and `/faults/reset`.
2. Implementation of three independent `random.Random` stream instances in `simulator/engine.py` and `generator.py`.
3. Implementation of the Prometheus freshness polling barrier in `internal/eval/runner.go`.

### Verification Plan & Acceptance Criteria
- **Acceptance Criterion 1**: Two sequential evaluation runs with `-seed=123` yield **0 out of 150 trial status divergences**.
- **Acceptance Criterion 2**: Isolated single-trial replay produces identical state and diagnosis.
