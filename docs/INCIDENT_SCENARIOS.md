# Fathom — Initial Incident Scenarios Specification

> **Document**: Incident Scenarios Specification  
> **Status**: Approved Test Suite Specification  
> **Purpose**: Standardized failure modes for simulation, diagnosis validation, and evidence verification.

---

## 1. Overview & Test Methodology

To ensure that Fathom's diagnosis engine is objective and evidence-backed, we define three primary incident scenarios. 

Each scenario specifies:
* **The Root Cause**: The physical or software fault injected.
* **Observed Metrics**: The time-series signals captured during the incident window vs. baseline.
* **Expected Diagnosis**: The correct diagnostic outcome.
* **Alternative Explanations**: Alternative hypotheses that must be systematically evaluated and ruled out based on metric proof.
* **Verification Method**: Concrete steps an engineer takes to confirm resolution.

---

## 2. Scenario A: Request Queueing & TTFT Degradation

### 2.1 Description & Root Cause
A sudden surge in concurrent requests (or a drop in available engine replicas) exceeds the serving engine's processing capacity (`max_num_seqs`). incoming requests accumulate in the queue waiting for KV block allocation.

### 2.2 Telemetry Profile & Metrics

```
  Metric Signal                               Baseline        Incident Period     Delta
  --------------------------------------------------------------------------------------
  vllm:time_to_first_token_seconds (P95)      0.15s           1.85s               +1133% (DEGRADED)
  vllm:num_requests_waiting                   0.2 reqs        38.5 reqs           +19150% (SPIKE)
  vllm:num_requests_running                   16.0 reqs       16.0 reqs (MAX)     0% (SATURATED)
  vllm:kv_cache_usage_perc                    42%             88%                 +109%
  vllm:request_time_per_output_token_seconds (P95) 0.025s    0.028s              +12% (NORMAL)
  DCGM_FI_DEV_GPU_UTIL                        85%             98%                 +15%
```

### 2.3 Diagnosis Output
* **Primary Cause**: `Inference Request Queue Saturation (Admission Delay)`
* **Confidence Level**: `HIGH`
* **Core Evidence**:
  1. `vllm:num_requests_waiting` spiked from 0.2 to 38.5 while `vllm:num_requests_running` hit max capacity (16.0).
  2. `vllm:time_to_first_token_seconds` increased by 1133%, directly matching the queue duration increase.
  3. `vllm:request_time_per_output_token_seconds` remained near baseline (+12%), confirming that the decode engine itself was not bottlenecked once execution started.
* **Refuted Alternative**: *Large Prompt Prefill Delay* — Refuted because the request prompt-token distribution did not increase during the incident window.

### 2.4 Resolution Verification
* Scale inference pod replicas or reduce upstream request rate until `vllm:num_requests_waiting` drops back below 1.0.

---

## 3. Scenario B: Inference Throughput & TPOT Degradation (KV Memory Pressure)

### 3.1 Description & Root Cause
Requests with long contexts or high output token generation fill the GPU's KV cache blocks (`PagedAttention`). When VRAM cache reaches capacity (95%+), the vLLM scheduler is forced to swap KV blocks to CPU RAM or preempt active requests, severely degrading token generation speed (ITL/TPOT).

### 3.2 Telemetry Profile & Metrics

```
  Metric Signal                               Baseline        Incident Period     Delta
  --------------------------------------------------------------------------------------
  vllm:request_time_per_output_token_seconds (P95) 0.022s    0.145s              +559% (DEGRADED)
  vllm:kv_cache_usage_perc                    65%             98.5%               +51% (CRITICAL)
  vllm:num_preemptions_total                  0               48                  +48 (EVIDENCE)
  vllm:num_requests_waiting                   0.5 reqs        2.1 reqs            +320%
  vllm:time_to_first_token_seconds (P95)      0.18s           0.24s               +33% (MINOR)
```

> **vLLM V1 note**: vLLM V1 removed the V0 `vllm:num_requests_swapped` gauge
> (the scheduler preempts and recomputes instead of swapping to CPU RAM). The
> KV-exhaustion evidence chain is therefore carried by
> `vllm:num_preemptions_total` (monotonic counter) plus
> `vllm:kv_cache_usage_perc` and the TPOT histogram. The Fathom simulator
> exposes `simulated:num_requests_swapped` under the `simulated:` namespace
> for backward-compatible demonstration only.

### 3.3 Diagnosis Output
* **Primary Cause**: `KV Cache Memory Exhaustion & Request Preemption`
* **Confidence Level**: `HIGH`
* **Core Evidence**:
  1. `vllm:kv_cache_usage_perc` reached 98.5% capacity (or dwelled at/above 90% for the majority of the incident window under preemption-cycle oscillation).
  2. `vllm:num_preemptions_total` advanced by 48 during the incident window (requests preempted/recomputed due to KV block exhaustion).
  3. `vllm:request_time_per_output_token_seconds` (TPOT) degraded by 559% due to preemption and recompute overhead.
* **Refuted Alternative**: *GPU Compute Hardware Throttling* — Refuted because `DCGM_FI_DEV_GPU_TEMP` was normal (64°C) and no clock throttle flags were present.

### 3.4 Resolution Verification
* Increase `gpu_memory_utilization` parameter (if VRAM headroom exists), enable prefix caching, or lower `max_num_seqs`. Verify that `vllm:num_preemptions_total` stops advancing.

---

## 4. Scenario C: Deployment or Configuration Regression

### 4.1 Description & Root Cause
A deployment configuration change (e.g., updating the serving container image or lowering `max_model_len` / `gpu_memory_utilization` in vLLM config) is applied to production, causing performance regression under standard traffic load.

### 4.2 Telemetry Profile & Metrics

```
  Metric Signal                               Baseline        Incident Period     Delta
  --------------------------------------------------------------------------------------
  vllm:time_to_first_token_seconds (P95)      0.14s           0.82s               +485% (DEGRADED)
  vllm:kv_cache_usage_perc                    55%             94%                 +70% (ELEVATED)
  Kubernetes Pod Deployment Event Timestamp   --              2026-12-12T01:05Z   CORRELATED
  http_requests_total (Arrival Rate)          45 req/s        44 req/s            -2% (UNCHANGED)
```

### 4.3 Diagnosis Output
* **Primary Cause**: `Serving Engine Configuration Regression`
* **Confidence Level**: `MEDIUM-HIGH`
* **Core Evidence**:
  1. Performance degradation step-function aligns exactly with Deployment Event timestamp (01:05Z).
  2. External traffic rate (`http_requests_total`) remained constant (-2%), ruling out an external traffic spike.
  3. Baseline capacity under identical load degraded post-deployment.
* **Refuted Alternative**: *Traffic Surge* — Refuted because incoming request arrival rate was unchanged before and after the event.

### 4.4 Resolution Verification
* Roll back the container image or config change to the previous revision. Verify that TTFT returns to < 0.15s baseline under 45 req/s traffic.
