# Fathom — Product Brief

> **Product**: Grafene Fathom (`fathom.grafene.in`)  
> **Category**: AI Infrastructure Reliability & Incident Investigation Platform  
> **Status**: Product Brief & Conceptual Framework

---

## 1. Executive Summary

**Fathom** is an intelligent reliability and evidence-backed incident investigation platform engineered specifically for production AI inference infrastructure.

As companies deploy LLMs and generative models at scale, inference stacks have evolved into complex, interdependent pipelines: GPU hardware, container orchestrators (Kubernetes), serving engines (vLLM, SGLang), request routers, and application logic. When inference workloads degrade (e.g., soaring Time-to-First-Token, dropped throughput, or KV cache exhaustion), pinpointing the root cause currently requires manual correlation across disparate dashboards, logs, and trace telemetry.

Fathom bridges this gap by automatically correlating signals across hardware, model serving, request scheduling, and application context to deliver **evidence-grounded incident diagnoses**.

---

## 2. Problem Statement

### The Complexity of AI Inference Observability
Traditional APM (Application Performance Monitoring) tools were built for CPU-bound, stateless web services. AI inference workloads exhibit fundamentally different performance characteristics:
* **Two-Phase Latency Profile**: Request latency is split into *Prefill* (compute/memory bandwidth intensive) and *Decode* (memory bandwidth bottlenecked).
* **Dynamic Batching & Memory Management**: Continuous batching and KV cache allocation introduce unpredictable queueing and preemption dynamics.
* **Non-Linear Metric Dependencies**: High GPU compute utilization does not guarantee high token throughput; high KV cache usage can trigger silent request preemptions and queue spikes.

### The Operations Pain Point
When a production AI workload experiences slowdowns:
1. SREs see high Application TTFT in Datadog/Grafana.
2. ML Engineers check vLLM metrics to see if requests are queueing.
3. Infra Engineers check NVIDIA DCGM to inspect GPU memory and thermal throttling.
4. Developers check recent deployment logs for code or prompt changes.

Connecting these dots manually during an active incident leads to high **MTTR (Mean Time to Resolution)** and frequent misdiagnoses.

---

## 3. What Fathom Is (and What It Is Not)

### What Fathom IS
* **An Evidence-Backed Incident Investigation Engine**: Collects metrics across infrastructure, serving engines, and application layers, performing statistical baseline comparison and deterministic hypothesis evaluation.
* **A Cross-Layer Correlator**: Links vLLM/SGLang queue states, GPU metrics (DCGM), Kubernetes events, and application requests into unified incident timelines.
* **Read-Only Infrastructure Assistant**: Provides structured diagnosis, supporting evidence, confidence scores, and recommended verification steps to engineering teams.
* **Self-Hostable & Privacy-First**: Can run entirely within the customer's VPC/cluster without streaming sensitive prompt data or proprietary telemetry to third parties.

### What Fathom IS NOT
* **Not a Generic AI Wrapper / LLM Chatbot**: Fathom does not ask an LLM to "guess" root causes from unstructured text. All diagnoses are derived deterministically from hard telemetry.
* **Not a Metric Storage Replacement**: Fathom integrates directly with existing metric sources (Prometheus, OpenTelemetry, Grafana) rather than replacing time-series databases.
* **Not an Automated Remediation Bot**: Fathom does not automatically restart pods, alter Kubernetes deployments, or adjust vLLM parameters without human validation.

---

## 4. Initial Target Market & User Personas

### Target Organizations
* **Inference-Heavy Startups**: AI voice platforms, LLM API providers, conversational AI agents, and code-generation services.
* **Mid-Market Engineering Teams**: Companies hosting fine-tuned or open-weight models (Llama 3, Qwen, DeepSeek) on private or neocloud GPU instances (Lambda Labs, RunPod, AWS EC2 GPU).
* **ML Platform Teams**: Internal platform teams supporting internal model deployments across enterprise product groups.

### Key Personas
* **ML Infrastructure / MLOps Engineer**: Needs visibility into vLLM engine internals, KV cache pressure, batching efficiency, and GPU memory saturation.
* **SRE / DevOps Engineer**: Responsible for uptime, SLAs, Kubernetes orchestration, and fast incident resolution.
* **Head of Infrastructure / CTO**: Cares about infrastructure cost efficiency, SLO compliance, and operational reliability.

---

## 5. Core Value Proposition & Working Hypothesis

### Value Proposition
> *"Reduce inference incident investigation time from hours to minutes by providing deterministic, evidence-backed diagnoses across model serving, GPU hardware, and application layers."*

### Hypotheses to Validate
1. **Differentiated Diagnosis**: Cross-layer metric correlation between vLLM engine state (queues, KV cache) and GPU metrics provides actionable insights that traditional APM tools miss.
2. **Deterministic Trust**: Engineers prefer deterministic metric correlation over speculative LLM-generated summaries.
3. **Developer-Friendly Setup**: A single Go control plane that queries Prometheus can deliver immediate value without requiring intrusive agent installs.

---

## 6. Key Success Metrics (Product KPIs)

* **Investigation Accuracy**: Ratio of confirmed root causes matched against injected or real incident conditions.
* **Time to Diagnosis (TTD)**: Time elapsed from anomaly detection to evidence report generation (< 30 seconds).
* **False Positive Rate**: Percentage of flagged anomalies that do not represent genuine performance degradation (< 5%).
* **Time to Onboarding**: Ability for a team with an existing Prometheus/vLLM setup to run Fathom locally or in k8s within 15 minutes.

---

## 7. Zero-Capital Infrastructure & Free Tier Strategy

Given that the project is bootstrapped without external investment capital, the architecture strictly maximizes free resources:

1. **Zero Cloud Infrastructure Cost**:
   - **Local Development & Simulation**: All development, workload generation, fault injection, Prometheus metrics collection, and PostgreSQL persistence run locally via Docker / Docker Compose. Zero cloud bill incurred during design and testing.
   - **No Paid GPU Cloud Deployment Required**: The Python inference simulator models vLLM/PagedAttention dynamics on CPU, eliminating the need to lease expensive cloud GPUs ($2–$8/hour) during initial prototyping.

2. **Ecosystem Free-Tier Integration (`*.grafene.in`)**:
   - **Web Dashboard & API Hosting**: Vercel Free Tier (Next.js App Router & Go Serverless / API routes) or self-hosted Docker on free compute tiers (Oracle Cloud Free Tier / Render / Railway free tier).
   - **Authentication (`signin.grafene.in`)**: Shared NextAuth v4 SSO integration over shared MongoDB Atlas M0 (Free Tier) cluster.
   - **Media & Export Storage (`cdn.grafene.in`)**: Shared Supabase Storage S3 / Go Serverless CDN.
   - **Customer Telemetry Storage**: Fathom queries the *customer's* existing Prometheus TSDB instance. Fathom does not store or host high-volume time-series metrics itself, avoiding massive cloud database storage bills.

