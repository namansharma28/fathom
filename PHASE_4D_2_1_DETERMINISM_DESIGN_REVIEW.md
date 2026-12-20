# Phase 4D.2.1 — Determinism Plan Design Review (`PHASE_4D_2_1_DETERMINISM_DESIGN_REVIEW.md`)

## 1. Revised Nondeterminism Inventory

Following the Phase 4D.2.1 design review, we refine our inventory of nondeterminism sources across the Fathom evaluation harness and simulator:

| Source | Location | Impact & Risk Analysis | Mitigation / Control Strategy |
| :--- | :--- | :--- | :--- |
| **1. Global Process-Wide Python `random` State** | `simulator/generator.py:28`, `simulator/engine.py:212, 230-363` | **High Risk**. Calling `random.seed(seed)` globally from FastAPI endpoints while background worker threads (`WorkloadGenerator`, `simulation_loop`) continuously consume random numbers causes race conditions and unpredictable state interleaving. | **Reject global seeding**. Adopt a dedicated, thread-safe instance-level per-trial RNG (`random.Random(seed)`) passed explicitly to all workload, token, and fault generators. |
| **2. Language-Dependent / Unstable Hash Functions** | `internal/eval/runner.go:591` (`hash(FaultType)`) | **Medium Risk**. The custom Go string hash function (`h = h*31 + int(s[i])`) is simple and stable, but lacks cryptographic or explicit domain separation. | Formalize the seed derivation contract using explicit numeric offsets per scenario rather than relying on arbitrary string hashes. |
| **3. Continuous RNG Stream Pollution Across Trials** | Background worker threads (`WorkloadGenerator`, `simulation_loop`) | **High Risk**. If background threads draw from a shared RNG stream across trial resets, timing differences or leftover background requests will consume random numbers out-of-sync, diverging future trials even with the same seed. | Pause or re-initialize background workload generation and reset RNG streams upon trial reset, ensuring each trial's workload generator starts from an identical initial PRNG state. |
| **4. Asynchronous Prometheus Scrapes & Wall-Clock Timing** | Prometheus `scrape_interval: 2s`, `simulator/main.py:45` (`time.sleep(0.05)`) | **Medium Risk**. Wall-clock dependent sleep (`time.Sleep(2-4s)`) before investigation creates scrape alignment jitter. | Replace or supplement arbitrary sleep with an explicit readiness barrier that polls Prometheus until post-injection metrics are observed. |
| **5. Concurrency & Reset State Leakage** | `SimulatedInferenceEngine` (`reset` endpoint) | **High Risk**. Resetting state while background threads are mutating queues (`waiting`, `running`, `swapped`) or history buffers causes data races and state corruption. | Enforce coarse-grained mutex locking (`self.lock`) during reset and purge all active queues, history, and metrics cleanly. |

---

## 2. RNG Ownership and Lifecycle Design

### 2.1 Instance-Level Per-Trial RNG (`random.Random`)
To avoid race conditions and state corruption in multi-threaded background loops:
- We will instantiate a dedicated `random.Random(trial_seed)` object upon trial initialization (or fault injection).
- This RNG instance will be passed explicitly to:
  - `WorkloadGenerator` (for Poisson inter-arrival times and token lengths).
  - `SimulatedInferenceEngine` (for fault parameter generation, burst sampling, and stochastic decode noise).

### 2.2 Continuous vs. Separated RNG Streams
- **Isolated Per-Phase Streams**: To guarantee that a trial is reproducible independently of how many background ticks or pre-trial warmups occurred, each phase (healthy baseline, fault injection, workload burst) will either initialize a fresh `random.Random(derived_subseed)` or share a deterministic seed sequence initialized at trial start.
- **Design Choice**: We choose a **deterministic trial-scoped RNG stream** initialized at trial start with `trial_seed`. All random draws within a trial (baseline ticks, workload generation, fault injection) consume from this single instance sequentially, ensuring exact reproducibility when the same seed is re-run.

---

## 3. Stable Seed Derivation

### 3.1 Formal Seed Derivation Contract
To ensure that a single trial can be reproduced independently of the rest of the benchmark run, seed derivation must be strictly deterministic and transparent:

$$\text{TrialSeed} = \text{BaseSeed} + (\text{ScenarioIndex} \times 10,000) + (\text{TrialIndex} \times 100) + \text{ScenarioOffset}$$

Where:
- `BaseSeed`: Provided via CLI flag `-seed` (default: `123`).
- `ScenarioIndex`: Stable ordinal position of the fault type in the evaluation run order (0 for healthy, 1 for `queue_spike`, 2 for `kv_exhaustion`, etc.).
- `TrialIndex`: 1-indexed trial number ($1$ to $N$).
- `ScenarioOffset`: Explicit numeric constant per scenario type:
  - `healthy`: `1`
  - `queue_spike`: `2`
  - `kv_exhaustion`: `3`
  - `config_regression`: `4`
  - `prompt_burst`: `5`
  - `holdout_combined`: `6`
  - `holdout_partial`: `7`

### 3.2 Recording Provenance
Every trial result JSON and CSV will record the exact `seed` used, allowing any individual trial to be re-run in isolation.

---

## 4. Reset and Concurrency Safety

### 4.1 Reset Semantics & Thread Safety
When `POST /faults/reset` or `POST /faults/{type}` is invoked:
1. Acquire `self.lock` across all engine mutations.
2. Stop or pause background workload generation momentarily, or reset its RNG stream to match the new trial seed.
3. Clear all active state collections:
   - `self.waiting = []`
   - `self.running = []`
   - `self.swapped = []`
   - `self.completed.clear()`
   - `self.submit_times.clear()`
   - `self.history.clear()`
   - Reset cumulative histograms (`ttft_histogram`, `tpot_histogram`) or re-initialize them for clean trial isolation.
4. Reset fault state: `_active_fault_id = ""`, `_active_fault_type = ""`, `_fault_injected_at = 0.0`, `_fault_params = {}`.
5. Release `self.lock`.

---

## 5. Timing and Telemetry Synchronization Design

### 5.1 Addressing Asynchronous Prometheus Scrapes
Arbitrary wall-clock sleeps (`time.Sleep(2-4s)` in Go) are insufficient to guarantee scrape alignment. We propose an **Explicit Readiness Barrier**:
1. After injecting a fault, instead of sleeping blindly for 2–4 seconds, the Go evaluation runner polls Prometheus (or Fathom's metrics endpoint) with short retries (e.g., every 250ms) until:
   - The metric anomaly (e.g., elevated `vllm:kv_cache_usage_perc` or `vllm:num_requests_waiting`) is observed in the scraped time series, **OR**
   - A maximum timeout (e.g., 5 seconds) elapses.
2. This guarantees that investigation execution always begins immediately after the first successful Prometheus scrape following fault manifestation, removing scrape-phase jitter.

---

## 6. Layered Verification Criteria

To prove determinism beyond aggregate metrics, we define a 7-layer verification suite:

1. **Layer 1 — Derived Trial Seeds**: Verify identical trial seeds are generated across runs for identical base seeds and scenario indices.
2. **Layer 2 — Fault Parameters**: Verify injected fault parameters (burst sizes, sustained RPS) are 100% identical for a given seed.
3. **Layer 3 — Generated Workload Inputs**: Verify prompt token lengths, output token lengths, and arrival timestamps generated by `WorkloadGenerator` match bit-for-bit across runs with the same seed.
4. **Layer 4 — Simulator State Trajectory**: Verify that at equivalent simulation ticks $T$, engine internal metrics (`num_requests_waiting`, `kv_cache_usage_perc`, `running_reqs`) are identical.
5. **Layer 5 — Scraped Telemetry**: Verify Prometheus scraped values match within expected float precision windows.
6. **Layer 6 — Diagnosis Inputs**: Verify the `DeltaCompare` maps and signal evaluations computed by `internal/engine` are identical.
7. **Layer 7 — Final Diagnosis & Status**: Verify identical `Status`, `LikelyCause`, and `Confidence` scores across repeated trials.

**Isolation Test**: Re-run a single failing trial (e.g., Run C Trial 14) in complete isolation with its exact recorded seed and verify 100% diagnostic reproduction.

---

## 7. Implementation Sequence

1. **Step 1: Simulator RNG Refactoring**: Introduce `random.Random(seed)` ownership into `SimulatedInferenceEngine` and `WorkloadGenerator`.
2. **Step 2: Seed Transmission API**: Update `POST /faults/{type}` and `POST /faults/reset` to accept and apply trial seeds to instance-level RNGs.
3. **Step 3: Go Evaluator Seed Contract**: Update `runner.go` to use stable numeric seed derivation and transmit the seed in injection payloads.
4. **Step 4: Readiness Barrier**: Implement post-injection metric observation polling in `runner.go` to eliminate scrape timing variance.
5. **Step 5: Verification Suite**: Execute dual-run determinism validation (-seed=123 run B vs run C) and measure trial status divergence (targeting 0/150 differences).

---

## 8. Explicit Guarantees and Limitations

- **Guarantee**: When instance-level PRNG seeding and reset semantics are enforced, identical scenario inputs produce identical workload streams and fault parameters.
- **Limitation**: Due to asynchronous network and Prometheus scrape mechanics, slight millisecond variations in scrape timestamps can still occur; however, our readiness barrier and multi-minute investigation windows ensure these variations do not alter diagnostic outcomes.
