# Fathom — Open Questions & Research Unknowns

> **Document**: Open Questions & Risk Register  
> **Status**: Active Tracking File  
> **Purpose**: Documenting technical risks, unvalidated hypotheses, and customer discovery topics.

---

## 1. Technical Unknowns & Engineering Risks

### 1.1 Prometheus Metric Granularity & Scraping Intervals
* **Question**: Prometheus scrape intervals in production often default to 15s or 30s. LLM inference queue spikes and TTFT micro-bursts can happen within 2–5 seconds.
* **Risk**: High scrape intervals may smooth out micro-burst queue spikes in Prometheus range queries, leading to lower confidence scores.
* **Mitigation / Next Step**: Test diagnosis engine sensitivity across different Prometheus scrape intervals (1s, 5s, 15s, 30s). Determine if streaming OpenTelemetry span metrics are required for high-frequency telemetry.

### 1.2 Multi-Model & Router Complexities
* **Question**: In complex production setups, request routers (like LiteLLM or custom vLLM routers) distribute traffic across multiple model replicas or dynamic LoRA adapters.
* **Risk**: Metrics aggregated across multiple heterogeneous replicas may obscure a single degraded pod.
* **Mitigation / Next Step**: Ensure the Go Prometheus Query Collector explicitly queries metrics grouped by `pod`, `instance`, or `model_replica` labels rather than relying solely on global cluster averages.

### 1.3 Baseline Definition Window Dynamics
* **Question**: How far back should the baseline window extend? (e.g., 1 hour prior vs. same hour 7 days prior).
* **Risk**: Diurnal traffic variations (e.g., higher load at 2 PM than 2 AM) could skew baseline comparisons if the window is too short or unaligned.
* **Mitigation / Next Step**: Implement dual baseline evaluation: immediate pre-incident window (T-1h) and historical rolling median.

---

## 2. Product & Market Assumptions Requiring Customer Validation

### 2.1 Willingness to Adopt a Specialized AI Reliability Tool vs. Datadog
* **Assumption**: Teams running vLLM/SGLang find existing APM tools (Datadog/Grafana) insufficient for pinpointing KV cache, preemption, and prefill/decode bottlenecks.
* **Validation Questions for Customers**:
  1. *"When an inference slowdown occurs today, what exact dashboards/logs do your engineers check first?"*
  2. *"How long does it currently take to determine if a TTFT spike is caused by prompt length vs queueing vs GPU thermal throttling?"*
  3. *"Would you deploy a self-hosted Go binary that connects to your internal Prometheus instance?"*

### 2.2 Autonomous Agent vs. Deterministic Evidence Cards
* **Assumption**: Infrastructure engineers prefer deterministic, evidence-backed metric comparisons over conversational AI chatbot agents.
* **Validation Questions for Customers**:
  1. *"Do you trust AI agents that summarize incidents using LLMs?"*
  2. *"Is a side-by-side evidence card showing metric deltas (Baseline vs. Incident) sufficient to make an operational decision?"*

---

## 3. Customer Discovery Roadmap

| Target Group | Discovery Goal | Key Metric / Criteria |
|---|---|---|
| **AI Startups (Voice & LLM APIs)** | Understand latency SLAs and TTFT pain points | TTFT SLA < 300ms |
| **GPU Neocloud Providers** | Explore cluster-wide GPU telemetry integration | DCGM & Kubernetes integration |
| **ML Platform Teams** | Test self-hosted Go control plane deployment ease | Time to deployment < 15 mins |
