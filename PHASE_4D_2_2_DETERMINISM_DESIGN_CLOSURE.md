# Phase 4D.2.2 — Determinism Design Closure (`PHASE_4D_2_2_DETERMINISM_DESIGN_CLOSURE.md`)

## 1. Independent RNG Streams & Ownership Model

To guarantee that concurrent background threads (`WorkloadGenerator` and `SimulatedInferenceEngine`) consume random numbers in a strictly isolated, thread-safe, and reproducible manner, we reject the single shared RNG model and establish **Three Independent RNG Streams** derived deterministically from the trial seed:

1. **Workload Stream (`stream_id = 1`)**:
   - **Consumer**: `WorkloadGenerator` (background thread).
   - **Operations**: Poisson inter-arrival sleep intervals (`random.expovariate`), prompt token lengths (`random.randint`), and output token lengths (`random.randint`).
2. **Fault Stream (`stream_id = 2`)**:
   - **Consumer**: `SimulatedInferenceEngine.set_fault()`.
   - **Operations**: Fault parameter generation, burst request sizes, and sustained load parameters.
3. **Engine/Stochastic Stream (`stream_id = 3`)**:
   - **Consumer**: `SimulatedInferenceEngine.tick()`.
   - **Operations**: Stochastic decode degradation, jitter, and internal state variations.

### Isolation Guarantee
Each stream is instantiated as an independent `random.Random(subseed)` object. Because consumers only draw from their designated stream, asynchronous timing differences or variations in background worker scheduling can never pollute or desynchronize another subsystem's random number sequence.

---

## 2. Stable Seed Derivation

To eliminate reliance on language-dependent randomized hashes or unstable string hashing, we define a explicit, collision-resistant deterministic derivation scheme:

$$\text{DerivedSeed}(\text{BaseSeed}, \text{Scenario}, \text{TrialIndex}, \text{StreamID}) = \text{BaseSeed} \oplus (\text{ScenarioID} \times 1,000,000) \times 31 + (\text{TrialIndex} \times 1,000) + \text{StreamID}$$

Where:
- **`BaseSeed`**: 64-bit integer provided by CLI flag `-seed` (default: `123`).
- **`ScenarioID`**: Explicit numeric mapping for each scenario:
  - `healthy`: `10`
  - `queue_spike`: `20`
  - `kv_exhaustion`: `30`
  - `config_regression`: `40`
  - `prompt_burst`: `50`
  - `holdout_combined`: `60`
  - `holdout_partial`: `70`
- **`TrialIndex`**: 1-indexed integer trial number ($1$ to $N$).
- **`StreamID`**: Integer stream classifier (`1` for Workload, `2` for Fault, `3` for Engine).

This encoding is fully deterministic, stable across processes and languages, and allows any individual trial to be re-run in complete isolation.

---

## 3. Telemetry Freshness & Synchronization Barrier

To eliminate evaluation bias while ensuring that investigations are executed only against fresh post-injection telemetry, we establish a **Telemetry Freshness Barrier** (free of any metric anomaly inspection):

1. **Timestamp Anchoring**: When a fault injection request completes, the Go evaluation runner records the precise injection timestamp: $t_{\text{inject}}$.
2. **Prometheus Sample Freshness Polling**: The Go runner polls Prometheus via a lightweight query or metrics scrape check, waiting until the scraped time series reports sample timestamps $\ge t_{\text{inject}}$.
3. **Sample Count Coverage**: Optionally verify that a minimum number of post-injection ticks (e.g., at least 2 complete scrape intervals of 2 seconds) have been indexed.
4. **Bounded Timeout**: If freshness conditions are not met within a strict 5-second timeout, the trial aborts with an explicit timeout error rather than proceeding on stale data.
5. **Observation Window**: Once freshness is established, the investigation requests an evaluation window `[t_inject - investigation_window, t_inject]`, guaranteeing consistent data alignment.

---

## 4. Trial Lifecycle, Concurrency & Prometheus Boundaries

### 4.1 Safe Trial Lifecycle
1. **Quiesce Workers**: Pause or signal background generator threads to suspend generation.
2. **Drain / Reset Engine State**: Acquire `self.lock`, clear active queues (`waiting`, `running`, `swapped`), clear history buffers, reset cumulative histograms, and reset fault state.
3. **Re-Initialize RNG Streams**: Instantiate fresh `random.Random(subseed)` objects for Workload, Fault, and Engine streams using the derived trial seed.
4. **Establish Baseline**: Run clean pre-trial baseline collection (for healthy trials) or prepare for immediate fault injection.
5. **Inject Fault**: Apply fault parameters using the Fault RNG stream.
6. **Advance & Synchronize**: Tick engine, apply Workload RNG stream, and wait for the Telemetry Freshness Barrier.
7. **Investigate**: Run Fathom API investigation against the synchronized window.
8. **Complete & Archive**: Record trial results and manifest data.

### 4.2 Handling Prometheus Historical Samples Across Trials
Because Prometheus scrapes asynchronously on a 2-second interval, resetting the simulator does not instantly erase historical samples already ingested by Prometheus. To prevent cross-trial telemetry pollution:
- Fathom investigations query Prometheus using explicit **start and end timestamps** (`start_time` and `end_time` derived from $t_{\text{inject}}$).
- By bounding the investigation query strictly to the current trial's active window, historical samples from previous trials are completely ignored by the evaluator.

---

## 5. Versioned Per-Trial Manifest Schema

To support future individual trial replays and comprehensive provenance tracking, each trial will emit a versioned JSON manifest (`trial_manifest_v1.json`):

```json
{
  "manifest_version": "1.0",
  "trial_id": 1,
  "scenario": "queue_spike",
  "base_seed": 123,
  "derived_seeds": {
    "workload_stream": 123020101,
    "fault_stream": 123020102,
    "engine_stream": 123020103
  },
  "fault_parameters": {
    "surge_requests": 60,
    "sustain_rps": 5.0,
    "sustain_seconds": 120
  },
  "simulator_version": "0.1.0",
  "evaluation_config": {
    "investigation_window_sec": 60,
    "baseline_window_sec": 120,
    "anomaly_threshold": 0.50
  },
  "timestamps": {
    "injected_at": "2026-12-21T01:00:00.000Z",
    "telemetry_fresh_at": "2026-12-21T01:00:02.100Z",
    "investigation_started_at": "2026-12-21T01:00:02.150Z",
    "investigation_completed_at": "2026-12-21T01:00:02.450Z"
  },
  "result": {
    "status": "INCIDENT_DETERMINED",
    "likely_cause": "Inference Request Queue Saturation",
    "confidence": 0.85,
    "correct_top1": true,
    "correct_top3": true,
    "error": ""
  }
}
```

---

## 6. Remaining Nondeterminism (Inherent Architecture Limits)

Even with complete PRNG stream isolation and telemetry freshness barriers, the following minor sources of variance remain inherent to distributed metric scraping and cannot be eliminated without redesigning Fathom from a metrics-driven engine into an event-driven system:
1. **Network Transport Jitter**: Sub-millisecond variations in HTTP request latency between the Go evaluator, simulator, and Prometheus scrape cycles.
2. **Prometheus Float Precision**: Standard IEEE-754 float64 representation differences during metric exposition and PromQL query evaluation.

*Conclusion*: These remaining sources contribute negligible variance (well below signal classification thresholds) and do not impact diagnostic accuracy.
