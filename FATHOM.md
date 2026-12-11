# Fathom — Product Context, Technical Research & Architecture Planning

You are helping me build **Fathom**, an AI infrastructure reliability and incident investigation platform under Grafene.

Your first responsibility is to understand the product, investigate the technical domain, and design a practical architecture. Do not immediately start implementing the entire product.

I want you to approach this as a serious infrastructure engineering project, not as a generic AI SaaS application or a portfolio demo.

---

# 1. Product Context

## What is Fathom?

Modern AI applications increasingly depend on complex inference infrastructure.

A typical production inference system may involve:

- GPU infrastructure
- Model-serving engines such as vLLM and SGLang
- Kubernetes and container orchestration
- Request gateways and load balancers
- Application APIs
- Model execution and scheduling
- KV cache and GPU memory management
- Monitoring, metrics, logs and distributed traces

These components are interconnected.

When an inference workload starts behaving unexpectedly, the problem may not be obvious.

For example:

- Time to First Token (TTFT) suddenly increases.
- Inter-token latency becomes inconsistent.
- Token throughput drops despite apparently healthy GPU utilisation.
- Requests accumulate in queues.
- KV cache usage approaches capacity.
- A deployment or configuration change causes performance regression.
- Application latency increases even though the model server appears healthy.

Engineers may have to investigate multiple systems, inspect different dashboards, correlate timestamps, examine logs, and manually determine which layer is responsible.

**Fathom's working thesis:**

Fathom aims to become an intelligent reliability and incident investigation layer for AI inference infrastructure.

It should connect signals across infrastructure, model serving, orchestration and application behaviour to help engineers understand:

1. What happened?
2. When did it begin?
3. Which components were affected?
4. What is the most likely underlying cause?
5. What actual evidence supports that diagnosis?
6. What should the engineer investigate or do next?
7. How can recovery be verified?

The important distinction is that Fathom should not simply display more metrics or generate generic AI explanations.

It should help establish relationships between signals and produce evidence-backed incident investigations.

This is a hypothesis that needs validation. Do not assume the market needs the product simply because the technology is interesting.

---

# 2. Initial Target Market

Our initial target customers are organisations operating their own AI inference infrastructure.

Potential customer categories:

- AI infrastructure startups
- Companies deploying LLM inference in production
- AI voice and conversational AI companies
- GPU cloud and neocloud providers
- Organisations operating private GPU clusters
- ML platform and infrastructure engineering teams

Potential users and buyers:

- CTOs
- Heads of Infrastructure
- ML Platform Engineers
- MLOps Engineers
- SREs
- Infrastructure Engineering teams

The first version should be useful to a small AI company operating inference workloads. Do not design an enterprise-only platform that requires a large engineering team to deploy.

The product should eventually support self-hosted deployment and keep customer telemetry under their control.

---

# 3. Initial Problem to Investigate

Start with one narrow question:

**Why did my AI inference workload become slow, and what evidence supports the explanation?**

Do not attempt to solve every infrastructure reliability problem.

Research these possible incident categories:

### Scenario A: Queueing and TTFT degradation

A workload receives increasing concurrent requests.

The request queue grows, TTFT increases, and users experience slower responses.

Investigate relationships between:

- Incoming request rate
- Concurrent requests
- Running requests
- Waiting requests
- Queue duration
- TTFT
- Request duration
- Output token throughput

### Scenario B: Inference throughput degradation

The inference system continues operating, but its output throughput drops.

Investigate:

- Input and output token rates
- GPU utilisation
- Model execution time
- Batch size
- Concurrency
- Scheduling behaviour
- Request distribution

Do not assume GPU utilisation alone explains throughput.

### Scenario C: Deployment or configuration regression

A new deployment or serving configuration causes performance to deteriorate.

Investigate:

- Deployment version
- Configuration changes
- Request latency before and after deployment
- Error rates
- Throughput
- Resource consumption
- Timeline correlation

Determine whether the deployment is a plausible cause or merely happened around the same time.

### Additional research: KV cache pressure

Understand how KV cache usage, memory pressure, request admission, and preemption can affect inference performance.

Do not implement every scenario immediately. Recommend the best first scenario based on technical feasibility and customer value.

---

# 4. Technical Research Required

Before designing the architecture, investigate the following.

## A. AI inference fundamentals

Understand:

- Time to First Token (TTFT)
- Inter-Token Latency (ITL)
- Time per Output Token (TPOT)
- End-to-end request latency
- Tokens per second
- Request concurrency
- Continuous batching
- Prefill and decode phases
- Request scheduling
- KV cache
- GPU memory utilisation
- GPU compute utilisation
- Request queues
- Admission control

Understand which metrics are useful for diagnosing which problems.

Do not just produce definitions. Explain how these metrics relate to each other during actual incidents.

## B. Inference engines

Research:

- vLLM
- SGLang

Prioritise vLLM for the initial integration because it provides a practical starting point.

Investigate its actual Prometheus metrics endpoint, metric names, metric types, and available tracing support.

Do not invent metrics or assume every version exposes identical metrics.

## C. Infrastructure observability

Research:

- Prometheus
- OpenTelemetry
- Distributed tracing
- Structured logging
- Grafana
- Kubernetes events
- NVIDIA DCGM metrics
- GPU telemetry

Determine how Fathom can correlate information from these sources.

Avoid building a replacement for Prometheus or Grafana.

## D. Existing products and competition

Research the current capabilities of:

- Datadog
- New Relic
- Grafana
- Resolve AI
- Cleric
- Komodor
- Relevant AI infrastructure monitoring platforms

Identify what they already solve.

Specifically investigate whether cross-layer inference incident diagnosis is genuinely differentiated or whether existing products already provide it.

Do not manufacture a competitive advantage.

## E. Investigation methodology

Research how to build a diagnosis engine that:

- Detects abnormal behaviour.
- Identifies relevant time windows.
- Correlates multiple signals.
- Compares baseline and incident periods.
- Identifies plausible causes.
- Distinguishes correlation from causation.
- Produces evidence for each finding.
- Reports uncertainty and alternative explanations.

Investigate deterministic diagnosis, statistical methods, and LLM-assisted investigation.

We should not use an LLM as a substitute for actual telemetry analysis.

---

# 5. Recommended Technology Stack

Use a practical, widely recognised stack. Avoid unnecessary technologies and architectural complexity.

My existing technical experience includes Go, TypeScript, Next.js, React, Python, Docker, Linux and full-stack application development.

I would prefer Go wherever it makes architectural sense.

## Main backend: Go

Use:

- Go
- Gin for HTTP APIs
- Standard Go concurrency patterns
- PostgreSQL integration through pgx or a suitable established library
- Prometheus Go client
- OpenTelemetry Go instrumentation where needed

Responsibilities:

- Incident lifecycle management
- Integration management
- Telemetry querying and orchestration
- Investigation execution coordination
- Evidence storage
- Incident APIs
- Background processing

Prefer a modular monolith initially.

Do not create microservices unnecessarily.

## Inference simulation: Python

Use:

- Python
- FastAPI
- Pydantic
- Prometheus Python client

Responsibilities:

- Simulated inference API
- Workload generation
- Fault injection
- Request-level measurements
- Simulated inference behaviour

Keep this component independent from the Go control plane.

Later, it should be possible to replace the simulator with a real vLLM deployment.

## Frontend: Next.js

Use:

- Next.js App Router
- React
- TypeScript
- Tailwind CSS
- shadcn/ui where useful
- Recharts for charts if required

The frontend is not the initial priority.

Build a useful incident investigation interface only after the underlying investigation pipeline works.

Avoid spending time on decorative dashboards.

## Storage

Use PostgreSQL for:

- Incident records
- Investigation results
- Evidence references
- Timeline events
- Integration configuration
- Historical findings

Do not introduce Redis, Kafka, ClickHouse or other infrastructure unless a real requirement emerges.

For the first local experiment, temporary or file-backed storage is acceptable.

## Observability

Use:

- Prometheus for metrics
- OpenTelemetry for tracing
- Grafana for visualising collected metrics
- Structured JSON logs

The system should be able to query real metrics rather than relying on manually supplied scenario descriptions.

## Development and deployment

Use:

- Docker
- Docker Compose
- Makefile for common development commands
- Environment variables for configuration
- Git for version control

The first prototype must run locally without requiring Kubernetes or an NVIDIA GPU.

---

# 6. Initial Architecture Concept

Explore the following architecture and improve it where necessary.

```text
                 Workload Generator
                         |
                         v
                Inference Simulator
                   (Python/FastAPI)
                         |
             +-----------+-----------+
             |                       |
             v                       v
       Prometheus Metrics       Structured Logs
             |
             v
       Fathom Go Backend
             |
      +------+-------+
      |              |
      v              v
  Metric Query    Incident Engine
      |              |
      |        +-----+------+
      |        |            |
      |        v            v
      |   Diagnosis     Evidence
      |     Engine      Correlator
      |        |            |
      +--------+------------+
               |
               v
        Investigation Result
               |
               v
          PostgreSQL
               |
               v
         Next.js Interface
```

This is only a starting point.

Evaluate whether the architecture should be simplified further for the first working prototype.

Do not introduce a separate AI agent service yet.

---

# 7. Diagnosis Engine Design

This is one of the most important parts of Fathom.

The initial diagnosis engine should be deterministic and evidence-driven.

For example:

If TTFT increases, investigate:

- Whether waiting requests increased.
- Whether concurrent requests increased.
- Whether request arrival rate changed.
- Whether model execution time changed.
- Whether GPU utilisation or memory behaviour changed.

A diagnosis might look like:

```json
{
  "incident": "ttft_degradation",
  "severity": "high",
  "time_window": {
    "start": "...",
    "end": "..."
  },
  "findings": [
    {
      "signal": "waiting_requests",
      "observation": "Increased significantly",
      "relevance": "Supports queueing as a possible contributor"
    },
    {
      "signal": "ttft",
      "observation": "Increased above baseline",
      "relevance": "Confirms user-facing latency degradation"
    }
  ],
  "likely_cause": "Inference request queue saturation",
  "confidence": "medium",
  "alternatives": [],
  "recommended_next_steps": [],
  "verification": []
}
```

This is an illustrative output schema, not a hardcoded answer.

The engine must derive its findings from collected data.

Requirements:

- Every finding must reference actual measurements.
- Include timestamps and metric names.
- Include baseline and incident-period comparisons.
- Do not claim causation based only on temporal coincidence.
- Distinguish observed facts from inferred explanations.
- Support alternative explanations.
- Represent uncertainty honestly.
- Never fabricate GPU or infrastructure telemetry.

An LLM may later convert structured findings into readable explanations or help an engineer explore evidence.

It must not invent evidence or independently declare a root cause without supporting measurements.

---

# 8. Fault Injection and Reproducible Testing

Create a controlled environment that can reproduce known failures.

The first environment should include:

- A Python inference API.
- A workload generator.
- Prometheus.
- The Go backend.
- Structured logs.
- Optional Grafana.

Create fault injectors that can simulate:

1. Request queue buildup.
2. Increased inference processing time.
3. A deployment/configuration regression.

For each scenario:

- Establish a normal baseline.
- Start the workload.
- Trigger the fault.
- Collect actual metrics.
- Record the incident window.
- Run the investigation.
- Compare the diagnosis against the known injected fault.
- Verify whether the system identifies the relevant evidence.

The simulator may use synthetic data, but label it clearly as simulated.

Never present simulated GPU measurements as real GPU telemetry.

The diagnosis engine should not receive the fault injector's internal scenario name or expected answer. It must independently investigate the observed signals.

---

# 9. Product and Engineering Principles

Follow these principles throughout development:

1. Evidence before conclusions.
2. No fabricated telemetry.
3. No hardcoded root causes.
4. No generic AI-generated incident summaries.
5. No unnecessary microservices.
6. No premature Kubernetes dependency.
7. No GPU hardware requirement for the first prototype.
8. No destructive automated remediation.
9. Read-only investigation initially.
10. Reproducible test scenarios.
11. Clear separation between observed facts and inferred causes.
12. Simple deployment and setup.
13. Minimal dependencies.
14. Every major component must have a clear reason to exist.

Fathom should eventually integrate with real customer infrastructure, not remain a simulation-only project.

The simulation is a development and validation environment, not the final product.

---

# 10. What I Want You To Produce First

Do not implement the complete application yet.

First inspect the existing workspace, repository and installed dependencies.

Preserve useful existing code. Do not overwrite existing work without explaining why.

Then perform technical research and produce these documents:

### docs/PRODUCT_BRIEF.md
Explain:
- What Fathom is.
- The problem it addresses.
- Initial target customers.
- The initial use case.
- What it is not.
- Product assumptions that still need validation.

### docs/TECHNICAL_RESEARCH.md
Explain:
- AI inference fundamentals.
- Important metrics.
- vLLM observability.
- SGLang observability.
- Prometheus and OpenTelemetry integration.
- Existing products and competitive landscape.
- Technical feasibility.
- Research sources and documentation links.

### docs/ARCHITECTURE.md
Include:
- Proposed architecture.
- Component responsibilities.
- Data flow.
- API boundaries.
- Database design.
- Telemetry collection.
- Investigation execution.
- Deployment architecture.

Include a Mermaid architecture diagram.

### docs/INCIDENT_SCENARIOS.md
Document the three initial fault scenarios.

Include:
- Expected behaviour.
- Metrics involved.
- Expected observations.
- Possible diagnoses.
- Alternative explanations.
- How to verify the result.

### docs/IMPLEMENTATION_PLAN.md
Break development into small, testable phases.

Prioritise a working incident investigation pipeline over the UI.

### docs/OPEN_QUESTIONS.md
List:
- Technical unknowns.
- Product assumptions.
- Customer discovery questions.
- Architectural decisions requiring validation.

---

# 11. Final Instructions

I am building this as an early-stage product under Grafene.

I am a third-year CSE student with experience in Go, TypeScript, Next.js, React, Python, Docker and Linux.

I can build the software, but I want the architecture to be technically sound and aligned with established engineering practices.

Do not overcomplicate the project to make it appear enterprise-grade.

Do not assume that an AI agent is necessary for every part of the product.

Do not start implementing everything before presenting the architecture and explaining its trade-offs.

At the end, give me:

1. Your recommended first incident scenario.
2. The simplest viable architecture.
3. The exact technologies and why each is needed.
4. The first implementation milestone.
5. The biggest technical risks.
6. The biggest assumptions that need customer validation.

**The goal is to build a small but genuinely useful inference incident investigation system, prove that it works, and then expand it based on real customer feedback.**