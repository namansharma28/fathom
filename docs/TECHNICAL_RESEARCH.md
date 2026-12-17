# Fathom — Technical Research & Domain Investigation

> **Document**: Technical Research  
> **Status**: Completed Research & Literature Review  
> **Focus**: AI Inference Metrics, Serving Engines (vLLM/SGLang), Telemetry Correlation, and Competitive Landscape

---

## 1. AI Inference Fundamentals & Metric Dynamics

LLM inference is fundamentally distinct from traditional stateless web service execution. Understanding the physical and architectural dynamics of transformer model serving is essential for accurate incident diagnosis.

```
                      INFERENCE REQUEST LIFECYCLE
                      
   Incoming Request ──► [ Queue / Admission ]
                              │
                              ▼
                     [ Prefill Phase ]  ──► Compute/Bandwidth Heavy
                              │              (Initial Prompt Processing)
                              ▼
                     [ Decode Phase ]   ──► Memory Bandwidth Bottlenecked
                              │              (Token-by-Token Generation)
                              ▼
                     [ Completion ]     ──► Output Stream Finished
```

### 1.1 The Two Phases of LLM Inference
1. **Prefill Phase (Prompt Processing)**:
   - Processes all input prompt tokens in parallel.
   - Matrix multiplications are compute-bound (FLOPs-intensive).
   - Compute requirement scales quadratically with prompt length ($O(N^2)$ for standard attention).
   - Generates the first token and populates the initial Key-Value (KV) cache.
   - Primary metric: **Time to First Token (TTFT)**.

2. **Decode Phase (Token Generation)**:
   - Autoregressive generation of output tokens, one token per iteration.
   - Memory bandwidth-bound (loading model weights and KV cache from High Bandwidth Memory (HBM) to SRAM for every single token).
   - Primary metrics: **Inter-Token Latency (ITL)** / **Time Per Output Token (TPOT)**.

### 1.2 Core Metrics Definition Table

| Metric | Short Name | Unit | Primary Dependency / Bottleneck |
|---|---|---|---|
| **Time to First Token** | TTFT | ms / sec | Queue wait time + Prefill execution duration |
| **Inter-Token Latency** | ITL | ms / token | GPU HBM Memory Bandwidth + KV Cache size |
| **Time per Output Token** | TPOT | ms / token | Average decode iteration speed across active batch |
| **End-to-End Latency** | E2E | sec | $\text{TTFT} + (\text{TPOT} \times \text{Output Tokens})$ |
| **Tokens per Second** | TPS | tokens/sec | Output throughput per request or aggregate cluster |
| **GPU Cache Usage** | KV Cache % | % (0-100) | Available GPU VRAM allocated to PagedAttention blocks |
| **Waiting Requests** | Queue Depth | count | Admission control backpressure, batch size limits |

---

## 2. Model Serving Engines: vLLM & SGLang Observability

### 2.1 vLLM Metrics Architecture
vLLM utilizes **PagedAttention** to allocate memory for KV caches in discrete blocks. It exposes native Prometheus metrics on its metrics endpoint (default `:8000/metrics`).

#### Critical vLLM Prometheus Metrics (V1 engine)

```prometheus
# Request Queuing & Batching States
vllm:num_requests_waiting{model="..."} gauge     # Requests queued waiting for KV allocation
vllm:num_requests_running{model="..."} gauge     # Requests currently executing in iteration
# V1 note: vllm:num_requests_swapped was REMOVED in V1 — the scheduler
# preempts/recomputes instead of swapping to CPU RAM. Use the preemption
# counter below as the KV-exhaustion evidence instead.

# Memory & Cache Health
vllm:kv_cache_usage_perc{model="..."} gauge      # Fraction of GPU KV cache blocks in use (0.0 - 1.0 ratio)
vllm:num_preemptions_total{model="..."} counter  # Total requests preempted/re-queued due to KV OOM

# Latency Histograms (request-level, cumulative)
vllm:time_to_first_token_seconds_bucket{le="..."}          # TTFT histogram
vllm:request_time_per_output_token_seconds_bucket{le="..."} # TPOT histogram (V1 name)
vllm:e2e_request_latency_seconds_bucket{le="..."}           # E2E request latency histogram

# Request Lifecycle Counters
vllm:request_success_total{model="..."} counter             # Finished requests (SUCCESS finish reason)

# Token Throughput Gauges
vllm:prompt_tokens_total{model="..."} counter               # Total prefill tokens processed
vllm:generation_tokens_total{model="..."} counter           # Total generated tokens
vllm:avg_prompt_throughput_tok_per_s gauge                  # Prefill token processing rate
vllm:avg_generation_throughput_tok_per_s gauge              # Decode token generation rate
```

### 2.2 SGLang Metrics Architecture
SGLang uses RadixAttention for KV cache reuse across tree-structured prompts. Its Prometheus endpoint exposes parallel signals:
* `sglang:num_running_reqs`: Active executing requests.
* `sglang:num_queue_reqs`: Queued requests.
* `sglang:gpu_cache_usage`: GPU KV cache utilization ratio.
* `sglang:radix_cache_hit_rate`: Prefix KV cache hit ratio (critical for prompt caching analysis).

---

## 3. Infrastructure & Hardware Telemetry (NVIDIA DCGM)

GPU infrastructure metrics are exposed via **NVIDIA Data Center GPU Manager (DCGM) Exporter** (`prometheus-dcgm-exporter`).

```prometheus
# GPU Compute & Memory Saturation
DCGM_FI_DEV_GPU_UTIL{gpu="0"} gauge         # GPU engine utilization (0-100%)
DCGM_FI_DEV_MEM_COPY_UTIL{gpu="0"} gauge    # Memory controller utilization (0-100%)
DCGM_FI_DEV_FB_USED{gpu="0"} gauge          # Framebuffer (VRAM) used (MB)
DCGM_FI_DEV_FB_FREE{gpu="0"} gauge          # Framebuffer (VRAM) free (MB)

# Thermal & Power Throttling
DCGM_FI_DEV_GPU_TEMP{gpu="0"} gauge         # GPU temperature (°C)
DCGM_FI_DEV_POWER_USAGE{gpu="0"} gauge      # Current power draw (Watts)
DCGM_FI_DEV_CLOCK_THROTTLE_REASONS         # Bitmask of throttle reasons (sw, hw, thermal, power)
```

### Key Insight: Compute Util vs. Memory Bandwidth Saturation
In LLM decode phases, `DCGM_FI_DEV_GPU_UTIL` might appear at 90-100%, but `DCGM_FI_DEV_MEM_COPY_UTIL` (memory bandwidth) is the true bottleneck. If memory bandwidth is saturated, adding more batch concurrency increases queueing without improving output token throughput.

---

## 4. Signal Correlation Matrix

| Incident Symptom | Primary Metrics Observed | Root Cause Hypothesis | Supporting Evidence Required |
|---|---|---|---|
| **High TTFT Spike** | `vllm:num_requests_waiting` $\uparrow$<br>`vllm:time_to_first_token_seconds` $\uparrow$ | **Queue Backpressure / Admission Delay** | High request arrival rate (`http_requests_total`), static `max_num_seqs` limit reached. |
| **High TTFT + Normal Queue** | `vllm:num_requests_waiting` $\approx 0$<br>`vllm:request_prompt_tokens` $\uparrow\uparrow$ | **Large Prompt Prefill Delay** | Prompt token count distribution (`vllm:request_prompt_tokens`) shifted to large context window (>16k tokens). |
| **High ITL / Slower Generation** | `vllm:kv_cache_usage_perc` $\approx 1.0$<br>`vllm:num_preemptions_total` $\uparrow$ | **KV Cache Exhaustion & Preemption** | KV cache usage maxed out, request preempted/recomputed instead of swapped to CPU RAM. Exposes `simulated:num_requests_swapped` under the `simulated:` namespace for backward-compatible demonstration only. |
| **E2E Latency Spike Across All Services** | `DCGM_FI_DEV_GPU_TEMP` > 80°C<br>`DCGM_FI_DEV_CLOCK_THROTTLE` != 0 | **Hardware Thermal Throttling** | DCGM throttle bitmask active, GPU core clock speed drop correlated with temperature peak. |
| **Post-Deployment Latency Regression** | Pod creation timestamp correlated with TTFT step increase | **Config Regression (e.g. `max_model_len` or `gpu_memory_utilization`)** | Deployment event timestamp aligns with metric shift; lower concurrency threshold. |

---

## 5. Competitive Landscape & Market Differentiation

```
                     COMPETITIVE POSITIONING MATRIX
                     
       High ┌─────────────────────────────────────────────────┐
            │                                                 │
            │                         FATHOM                  │
   Inference│                    (Deterministic               │
   Specific │                      Correlator)                │
   Depth    │                                                 │
            │  vLLM Dashboard                                 │
            │  (Grafana Plugin)        Cleric / Resolve AI    │
            │                          (Generic AI SRE Agents)│
            │                                                 │
            │  Datadog / New Relic                            │
            │  (General APM)                                  │
       Low  └─────────────────────────────────────────────────┘
            Low                                            High
                           Automation & AI Autonomy
```

### 5.1 Competitor Evaluation

1. **Datadog / New Relic (General APM)**:
   - *Strengths*: Comprehensive infra dashboards, logs, traces, alerting rules.
   - *Weaknesses*: Lack deep domain-specific knowledge of inference internals (PagedAttention blocks, prefill vs decode separation, KV cache preemptions). Expensive per-host telemetry costs.
   - *Fathom Advantage*: Domain-specific inference correlation engine that interprets vLLM engine states out of the box.

2. **Cleric / Resolve AI / Komodor (AI SRE Agents)**:
   - *Strengths*: Automated incident triage, log parsing, Slack integration, Kubernetes pod inspection.
   - *Weaknesses*: Rely heavily on non-deterministic LLM prompts to read logs; prone to hallucinations or generic advice ("check pod memory").
   - *Fathom Advantage*: Deterministic hypothesis evaluation backed by statistical baseline metrics before presenting findings.

3. **Grafana + Prometheus (Custom Dashboards)**:
   - *Strengths*: Flexible, open-source, de facto standard for metric collection.
   - *Weaknesses*: Dashboards are passive. SREs must manually correlate 10+ panels during an incident to figure out why TTFT is spiking.
   - *Fathom Advantage*: Automated active correlation layer sitting on top of Prometheus.

---

## 6. Technical Feasibility & Research References

* **vLLM Metrics Documentation**: [vLLM Production Observability Docs](https://docs.vllm.ai/en/latest/serving/metrics.html)
* **Prometheus HTTP API v1 Specification**: [Prometheus Query API](https://prometheus.io/docs/prometheus/latest/querying/api/)
* **NVIDIA DCGM Exporter**: [NVIDIA DCGM Metrics List](https://github.com/NVIDIA/dcgm-exporter)
* **OpenTelemetry Semantic Conventions for Generative AI**: [OTel GenAI Tracing Specs](https://opentelemetry.io/docs/specs/semconv/gen-ai/)
