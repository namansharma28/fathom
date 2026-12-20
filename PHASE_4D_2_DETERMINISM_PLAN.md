# Phase 4D.2 — Determinism Plan (`PHASE_4D_2_DETERMINISM_PLAN.md`)

## 1. Nondeterminism Source Inventory

Our comprehensive audit of the Go evaluation harness, simulator engine, workload generator, FastAPI application, and Prometheus timing configuration identified the following sources of nondeterminism:

| Source | Location | Reachability & Impact | Controllability |
| :--- | :--- | :--- | :--- |
| **1. Python `random` module calls** | `simulator/generator.py:28` (`random.expovariate`), `simulator/generator.py:34-35` (`random.randint`), `simulator/engine.py:212` (`random.randint`), `simulator/engine.py:230-363` (`random.randint`, `random.random`) | **Fully reachable**. Directly controls Poisson request arrival intervals, prompt/output token lengths, fault duration parameters, burst magnitudes, and stochastic decode degradation. **Primary source of trial-level divergence.** | Controllable via `random.seed(seed)` in Python per trial/reset. |
| **2. Go Trial Sleep Jitter** | `internal/eval/runner.go:332` (`time.Sleep(time.Duration(2+r.Intn(3)) * time.Second)`) | **Fully reachable**. Introduces a random 2–4 second wall-clock sleep before triggering the investigation, aligning with asynchronous Prometheus scrape cycles. | Already seeded via Go `math/rand`, but does not control simulator timing. |
| **3. Asynchronous Prometheus Scrapes & Ticks** | `simulator/main.py:45` (`time.sleep(0.05)` in background thread), Prometheus `scrape_interval: 2s` | **Fully reachable**. The simulator updates its state every 50ms (`TICK_SECONDS`), while Prometheus scrapes every 2 seconds. The exact phase alignment between when a fault is injected and when Prometheus scrapes metrics creates trial-to-trial variance in observed metric deltas. | Can be controlled by replacing wall-clock dependent ticks with a logical/deterministic tick counter or deterministic synchronization barrier. |
| **4. Time-based Fault Expiration & Sustain Windows** | `simulator/engine.py:236` (`time.time() + ...`), `simulator/engine.py:261` | **Fully reachable**. Sustained arrival phases (`queue_spike`, `kv_exhaustion`) depend on `time.time() >= until`. | Controllable if we replace `time.time()` with a mockable/controllable logical clock or simulate time progression per tick. |
| **5. Go Map Iteration & Concurrency** | Various map traversals in Go engine / evaluation metrics | Low impact on trial outputs, but map key iteration order in Go is randomized. | Can be stabilized by sorting keys where deterministic iteration is required. |

---

## 2. Proposed Deterministic Seed & Timing Contract

To achieve trial-level reproducibility (identical inputs, identical workload generation, identical fault parameters, and identical metric trajectories), we establish a **Deterministic Seed & Logical Timing Contract**:

### 2.1 Per-Trial Seed Transmission
1. **Seed Derivation**: The Go evaluator already derives a unique per-trial seed:
   $$\text{seed} = \text{cfg.Seed} + i \times 1000 + \text{hash}(\text{faultType})$$
2. **API Contract Extension**: The simulator's fault injection (`POST /faults/{type}`) and reset (`POST /faults/reset`) endpoints will accept an optional `"seed": int` parameter in the JSON request body.
3. **Python PRNG Initialization**: Upon receiving a fault injection request (or reset) with a seed, the simulator will execute:
   ```python
   random.seed(seed)
   ```
   This ensures that every trial's workload generation, burst generation, prompt token sizing, and fault parameter selection start from an identical pseudo-random number sequence.

### 2.2 Reset Semantics
- `POST /faults/reset` will also accept `"seed": int` (or inherit a base seed) to ensure that the baseline clean state and subsequent trial initializations are pristine and reproducible.
- All request queues (`self.waiting`, `self.running`, `self.swapped`, `self.completed`), history buffers, and histogram counters are fully zeroed/reset on `reset`.

### 2.3 Timing & Synchronization Controls
To eliminate asynchronous scrape alignment jitter and wall-clock variance:
1. **Deterministic Tick Advancement (Logical Clock)**: 
   - Instead of relying purely on real-time `time.time()` elapsed inside background threads (`simulation_loop`), the simulator engine can support an optional test/deterministic mode where ticks are advanced explicitly or synchronized with request arrivals.
   - For evaluation trials, we can ensure that the delay between fault injection and investigation is defined in terms of deterministic engine ticks (e.g., exactly 40 ticks = 2.0 simulated seconds) rather than unconstrained wall-clock `time.Sleep`.
2. **Prometheus Scrape Synchronization**:
   - Since the evaluator queries the Fathom API (`/api/v1/investigations`), which queries Prometheus, and Prometheus scrapes every 2 seconds, we can introduce a small, fixed synchronization wait (or query retry with backoff until metric timestamps reflect post-injection ticks) to ensure the investigation window consistently covers the exact same number of simulator ticks.

---

## 3. Implementation Plan

### 3.1 Files to Modify
1. **Simulator (`simulator/main.py`)**:
   - Update `POST /faults/{fault_type}` and `POST /faults/reset` to extract `seed` from request bodies and call `random.seed(seed)`.
2. **Simulator Engine (`simulator/engine.py`)**:
   - Ensure `set_fault` and `reset` properly re-seed Python's `random` module when a seed is provided.
   - (Optional) Replace real-time `time.time()` checks in sustained arrival loops with elapsed tick counts or mockable time steps if necessary for absolute clock determinism.
3. **Go Evaluation Runner (`internal/eval/runner.go`)**:
   - Update `SimulatorClient.InjectFault` and `Reset` to pass the trial `seed` in the JSON payload.

### 3.2 Backward Compatibility
- If `seed` is omitted (e.g., interacting with older simulator builds), the simulator falls back to unseeded behavior (preserving backward compatibility).
- The Go evaluator already generates `seed` for every trial, so transmitting it requires zero changes to user-facing CLI flags.

### 3.3 Test Cases
1. **Unit Test: Seed Repetition**: Inject the same fault type with the exact same seed twice in a row; assert that the generated request prompt sizes, burst counts, and fault parameters are 100% identical.
2. **Integration Test: Trial Reproducibility**: Run two sequential 150-trial evaluations with `-seed=123`; assert that **0 out of 150 trials** exhibit status or diagnosis divergence.

---

## 4. Verification Strategy

1. **Parameter Equivalence**: Log the generated prompt tokens, burst sizes, and fault parameters for two trials with identical seeds and verify exact equality.
2. **Workload Equivalence**: Verify that Poisson inter-arrival sleep sequences generated by `random.expovariate` match across runs with the same seed.
3. **End-to-End Run Reproducibility**: Execute Run B (`-seed=123`) and Run C (`-seed=123`) after applying the determinism contract; verify that trial status divergence drops from 48/150 to **0/150**.

---

## 5. Known Limitations
- **Prometheus Scrape Interval**: Prometheus scraping asynchronous pull model inherently has a ±scrape_interval jitter unless metrics are pushed or queried directly from the simulator's internal state. However, since Fathom's investigation queries Prometheus over a multi-minute window (`investigation-window`), small 2s scrape boundary shifts are largely smoothed out by window aggregation, provided the simulation tick count within the window is identical.
