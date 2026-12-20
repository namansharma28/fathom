# Fathom — Investor / Incubator Pitch

> **Working deck content, not a claim of commercial traction.** Prepared 20 December 2026 from the repository documentation, evaluation reports, and public competitor pages linked below. Internal benchmark results are simulation-only. Customer, revenue, pricing, market-size, and live-production validation data were not present in the source material and are marked as open items rather than estimated.

## Executive pitch

**Fathom is an early-stage, read-only investigation layer for AI inference infrastructure.** It compares serving telemetry before and during an incident, evaluates deterministic root-cause hypotheses, and returns supporting/refuting measurements plus verification steps. The initial wedge is vLLM inference incidents—especially queue/TTFT degradation and KV-cache pressure—on top of a customer's existing Prometheus.

**Investor framing:** We are testing whether inference operators will pay for a focused, evidence-linked diagnosis workflow that reduces manual cross-dashboard investigation. This is a product thesis, not a validated customer outcome yet.

### At a glance

| | Current evidence |
|---|---|
| Product stage | Working Go investigation backend and Python inference simulator; external vLLM connection is documented. |
| Validation | 150 completed simulator trials in the latest cited 4C.2 core repeat; no real-GPU/live-vLLM diagnosis validation documented. |
| Latest benchmark | 50.8% overall Top-1 root-cause accuracy; 75.0% Top-3; 100% binary detection recall on the five simulated scenario groups. |
| Important limitation | Prompt-burst Top-1 was 0/30; KV-exhaustion Top-1 was 13/30 (43.3%). Healthy trials included 5/30 abstentions. |
| Customers / revenue / pilots | Not documented. Do not present as zero or positive without founder confirmation; status to be filled in. |
| Fundraise / incubator ask | Amount, instrument, runway, and use of funds not documented; founder to complete. |
| Market size | No defensible TAM/SAM/SOM calculation in the source documents. Use the bottom-up method in Slide 10 after building a sourced account list. |

---

## Slide 1 — Cover

### Fathom
**Evidence-backed incident investigation for AI inference**

When inference slows down, Fathom helps engineers connect serving metrics to a likely explanation—and shows the evidence behind it.

- Grafene
- Presenter: **[Founder name and role]**
- Contact: **[Email / website]**
- Stage: **[Confirm current stage]**

**Talk track:** AI inference adds serving-specific failure modes—queue admission, prefill/decode behavior, and KV-cache pressure. Fathom aims to turn those signals into a concise, reviewable investigation rather than another passive dashboard.

## Slide 2 — The problem: inference incidents cross layers

During an inference slowdown, an engineer may need to correlate:

1. User-facing latency, especially TTFT and output-token latency.
2. vLLM scheduler state: waiting/running requests, KV-cache use, preemptions.
3. GPU utilization, memory, temperature, and throttling.
4. Traffic and request shape, including concurrency and prompt length.
5. Recent deployment or configuration changes.

These indicators are often split across existing metrics, dashboards, logs, and teams. A high GPU utilization number alone does not establish whether the bottleneck is queueing, prefill, decode, or memory pressure.

**Evidence status:** This is the problem hypothesis described in the product brief. The repository has no customer interviews, incident time studies, or quantified MTTR baseline. Replace with a customer quote and measured workflow before claiming the pain is universal.

**Talk track:** Fathom is not trying to replace the telemetry stack. It is intended to do the cross-signal investigation that an engineer otherwise performs manually.

## Slide 3 — Product: from time window to reviewable diagnosis

**Proposed workflow**

1. Connect to the customer's Prometheus API (read-only).
2. Select an incident window; compare it with a preceding baseline window.
3. Calculate signal statistics and deltas.
4. Apply deterministic inference-specific hypotheses.
5. Return a likely cause or abstain when evidence is insufficient, with findings, alternatives, and verification steps.

**Illustrative evidence card**

| Observed measurement | Baseline | Incident | Interpretation |
|---|---:|---:|---|
| Waiting requests | Low | Elevated | Supports queue pressure |
| TTFT P95 | Lower | Higher | Confirms first-token degradation |
| TPOT P95 | Near baseline | Near baseline | Weighs against a decode-throughput cause |

Values above are an example of the shape of the result, not a customer incident or a universal threshold.

**What it is / is not**

- **Is:** read-only investigation and evidence organization over existing telemetry.
- **Is not:** a Prometheus replacement, prompt-content collector, generic AI chat wrapper, or autonomous remediation agent.
- **Initial scope:** vLLM + Prometheus; the simulator supports reproducible fault injection.

## Slide 4 — Why inference needs a focused investigation layer

| Inference behavior | Why it matters in an incident |
|---|---|
| TTFT combines queue wait and prefill | High TTFT has multiple plausible causes; it needs corroborating queue and request-shape evidence. |
| Decode is token-by-token | TPOT / inter-token latency can degrade independently of TTFT. |
| Continuous batching and KV allocation affect scheduling | Queue depth and KV-cache pressure can interact and can be hard to interpret from a single metric. |
| Scrape resolution can smooth short bursts | Prometheus scrape interval and window choice may hide 2–5 second events; sensitivity remains to be tested. |

These are technical reasons for the wedge, not proof of market demand or an estimate of economic loss. Fathom's value must be shown against an engineer's existing dashboards and workflows.

## Slide 5 — Initial customer and buyer

**Initial ICP hypothesis**

- AI API providers and AI product companies operating self-hosted or dedicated inference.
- Teams running vLLM on GPU infrastructure and already scraping Prometheus metrics.
- Small ML platform / SRE teams where an inference incident pulls multiple engineers into manual triage.

**Users:** ML infrastructure / MLOps engineers, SREs, platform engineers.
**Economic buyer hypothesis:** Head of Infrastructure, CTO, or platform engineering leader.

**Qualifying signals for design partners**

- Production vLLM workload and an existing Prometheus endpoint.
- An on-call owner who has investigated TTFT, TPOT, queue, or KV-cache incidents.
- Permission to run a read-only pilot and label known incidents or controlled tests.
- Willingness to share time-to-diagnosis baseline and evaluate the report's usefulness.

**Discovery questions**

1. Describe the last inference performance incident and the tools/people involved.
2. How long did it take to establish the likely cause, and how was that measured?
3. Which metrics are reliably available at the time scale needed?
4. Would you run a self-hosted read-only tool against internal Prometheus?
5. What would make the evidence insufficient or untrustworthy?
6. Who owns budget and procurement for this workflow?

## Slide 6 — Current product and maturity

| Capability | Status based on repository docs |
|---|---|
| Go API / investigation engine | Implemented as a backend prototype; investigates time windows and returns structured diagnoses/evidence. |
| Prometheus collection | Implemented/documented for Prometheus range queries. |
| vLLM integration | Setup and metric preflight are documented; no successful live-vLLM diagnosis validation is included in the reviewed evidence. |
| Simulator / fault injection | Implemented as a CPU-based Python simulator; used for repeatable evaluation. |
| PostgreSQL persistence | Optional in the external integration guide; backend can run without persistence when DB is unavailable. |
| GPU / DCGM integration | Discussed in product and architecture docs; real GPU/DCGM data is not established by the current validation evidence. |
| SGLang, Kubernetes events, application traces | Research/roadmap topics; not demonstrated as current integrations in the external integration guide. |
| Dashboard | Described in architecture planning; no web application is present in the supplied repository snapshot. |
| Automation / remediation | Explicitly out of current product scope; read-only by design. |

**Talk track:** This is a backend-first prototype, not a finished production SaaS. Its strongest current asset is the repeatable evaluation loop and the narrow telemetry-investigation workflow. The next proof point is a customer-run evaluation against real vLLM telemetry.

## Slide 7 — What the evaluation says (and does not say)

**Latest cited run:** `eval_run_4c2_core_repeat`, simulator v0.1.0, generated 19 Dec 2026. 150/150 trials completed: 30 each for healthy, queue spike, KV exhaustion, config regression, and prompt burst.

| Metric | Result | Readout |
|---|---:|---|
| Binary incident-detection recall | 100% | All simulated fault trials were detected under this run's status metric. |
| False-positive rate on healthy | 0% | No healthy trial was labeled a determined incident; **5/30 were abstentions**, not clean all-clear results. |
| Overall Top-1 cause accuracy | 50.8% | The leading diagnosis was correct in about half of trials; not ready to claim reliable root cause. |
| Overall Top-3 cause accuracy | 75.0% | Correct cause was in the top three for three quarters of trials. |
| Queue spike Top-1 | 27/30 (90.0%) | Best-supported scenario in this run. |
| KV exhaustion Top-1 | 13/30 (43.3%) | Material confusion remains; 29/30 detected as incidents, but diagnosis was often wrong. |
| Config regression Top-1 | 21/30 (70.0%) | Promising simulated result; needs real deployment-event evidence. |
| Prompt burst Top-1 | 0/30 (0.0%) | Current engine did not correctly identify this root cause. |
| Median reported detection delay | ~3.05–3.07 s by scenario | Simulator benchmark only; not a measured live end-to-end customer investigation SLA. |

**Honest investor takeaway:** Detection is ahead of diagnosis. The prototype can identify the presence of injected faults in its tested synthetic scenarios, but root-cause discrimination is not yet sufficiently reliable for a broad performance claim. Improve measurement validity, capture discriminating prompt/traffic signals, validate abstention behavior, then evaluate on frozen holdouts and real workloads.

**Do not say:** “100% accurate,” “zero false alarms in production,” “reduces MTTR,” or “diagnoses in three seconds” without real-world validation. These are unsupported by the simulation report.

## Slide 8 — Competitive landscape

Fathom competes with the current workflow as much as with a vendor: engineers can use dashboards, alerts, traces, and their own incident expertise. The vendors below describe broad capabilities on their own sites; the table is a product-positioning summary, not an independent feature benchmark.

| Alternative | Publicly described focus | Overlap with Fathom | Fathom's potential wedge / limitation |
|---|---|---|---|
| **Datadog Agent Observability** | Agent traces, evaluation, datasets, quality/cost/latency monitoring, and correlation with APM/infra. | Broad AI application observability and troubleshooting. | Potential wedge: a narrow, deterministic investigation focused on serving-engine metrics and self-hosted Prometheus. Limitation: Datadog already offers broad correlation and may add serving depth. |
| **New Relic AI Observability** | Full-stack AI monitoring, AI traces, app/infrastructure context, cost/latency/error signals, and agent/tool visibility. | AI/application observability and cross-stack insights. | Potential wedge: vLLM-specific operational hypotheses and evidence cards. Limitation: incumbent platform breadth and integrations. |
| **Grafana Cloud** | AI/agent observability, AI-assisted operations, investigations, and an existing observability platform. | Closest adjacent platform in the Prometheus/Grafana ecosystem; broad incident investigation. | Potential wedge: focused inference diagnosis as a layer over existing Prometheus. Limitation: Grafana's native investigations and AI features could reduce the gap. |
| **Langfuse** | Open-source/self-hostable AI engineering and LLM application tracing, sessions, latency timelines, and integrations. | Self-hosting, AI telemetry, trace-based debugging. | Potential wedge: infrastructure-serving signals rather than primarily application/LLM traces. Limitation: overlap can grow as products add infrastructure context. |
| **Resolve AI** | Autonomous SRE platform for on-call, incident resolution, operational tasks, and guarded actions. | Incident investigation and RCA. | Potential wedge: deterministic, read-only, narrow inference diagnosis. Limitation: Resolve markets end-to-end autonomous resolution and publishes much stronger operational claims; do not imply Fathom competes on autonomy today. |
| **Cleric** | Production change verification, alert investigation, evidence, proposed fixes, and fix verification. | Incident evidence and SRE workflows. | Potential wedge: inference-specific metrics and human-reviewed diagnosis. Limitation: Cleric's workflow spans changes, on-call, and remediation beyond Fathom's scope. |
| **Komodor** | Kubernetes operations / agentic operations, troubleshooting, and governed workflows. | Kubernetes incidents and operational RCA. | Potential wedge: model-serving internals (queue, TTFT/TPOT, KV cache). Limitation: Kubernetes context and operational workflows may overlap substantially. |
| **Grafana + Prometheus + in-house rules** | Existing metrics, dashboards, alerting, and custom panels/rules. | Default substitute and likely first competitor. | Potential wedge: active cross-signal investigation without replacing the stack. Limitation: low-cost teams can build custom dashboards/rules themselves. |

### Positioning statement to test

> **For teams operating vLLM who already have Prometheus, Fathom is the inference-incident investigation layer that turns serving telemetry into a traceable diagnosis and verification plan—without shipping telemetry to a third-party AI model or taking remediation actions.**

This statement is a hypothesis. It must be validated in customer interviews and competitive trials. Avoid claiming competitors are “LLM-only,” “hallucinate,” or lack inference support; the public product pages do not substantiate those claims.

### Competitor data caveats

- Product descriptions above come from vendor pages, accessed 20 Dec 2026; they are not independent audits.
- Resolve and Cleric publish outcome/accuracy metrics on their sites. Those are vendor-reported, measured under their own definitions and populations; they are not comparable to Fathom's simulator results.
- Public list pricing was not established in the reviewed sources. Do not compare prices or claim cost advantage until quotes and deployment costs are collected.
- This is not exhaustive. Interview buyers about internal tooling and specialist products; add GPU cloud / inference platform monitoring vendors after validating the exact customer stack.

### Competitor-reported quantitative claims observed

These are included for diligence context—not as verified facts or apples-to-apples benchmarks.

| Vendor | Claim on its public page | Qualification |
|---|---|---|
| Datadog | Says its tracing technology is trusted by 60% of the Fortune 500. | Company claim about tracing technology, not AI observability adoption or inference diagnosis performance. |
| Resolve AI | Claims 80% of pages closed autonomously, 10× faster MTTR, and 64% fewer incidents. Its landing page also reports 63% share of verified production incidents solved and 4.9 minutes to the coding agents' best pass rate, versus 31% / 29% and 10.6 / 13.5 minutes for Codex / Claude Code in its comparison. It shows projected investigation cost at 50% of a frontier model. | Vendor-defined measurement and comparisons; landing-page methodology and independent replication were not established here. Do not compare these numbers to Fathom's synthetic fault trials. |
| Cleric | Reports closing 58% of alerts without engineer response (May 20–Oct 15, 2026); an average optional engineer rating of 4.08/5 with 83% of ratings at 4 or 5 (Sep 15–Oct 14, 2026); and that 51% of resolved incidents in Q3 2026 were fixed by applying its suggested remediation. | Vendor-published production/customer-tenant data, with vendor's own verdict and sampling windows. Not independently audited here. |
| Komodor | Customer stories on its homepage include a Cisco claim of an estimated 40% ticket reduction and over 80% faster MTTR; another cited customer story reports 63% MTTR reduction. | Customer/case-study claims are not independently validated here and may reflect different deployments and definitions. |
| Grafana Cloud | The AI Observability page says customers report 35–50% telemetry-cost reductions from Adaptive Telemetry. | Adjacent telemetry-optimization feature, not a result of its AI incident-investigation product. |

## Slide 9 — Differentiation and defensibility

**Potential differentiation to prove**

1. Inference-specific interpretation of queue, TTFT, TPOT, KV-cache, and preemption signals.
2. Evidence provenance: each finding tied to an observed baseline/incident delta.
3. Deterministic verdict and explicit abstention rather than unsupported certainty.
4. Read-only/self-hosted deployment aligned with customers that keep telemetry inside their environment.
5. An evaluation harness that tests diagnosis against injected faults without passing the ground-truth label to the diagnoser.

**Potential moat, not yet established**

- A growing library of labeled, customer-approved inference incident patterns.
- More reliable diagnosis across serving engine versions and telemetry gaps.
- Integration depth and verified remediation/verification playbooks.
- Trust earned through transparent evidence and measurable outcomes.

Rules, metric names, and a simulator alone are not a durable moat. Patent strategy is only a draft in [PATENT_STRATEGY.md](./PATENT_STRATEGY.md): it is not evidence that an application has been filed, that any claim is novel, or that protection will be granted. Obtain an independent prior-art/legal review before making IP claims.

## Slide 10 — Market and sizing

**Current state:** The source documents contain target-customer hypotheses but no verified count of eligible accounts, market-spend source, or defensible TAM/SAM/SOM. Do not insert a generic “AI observability market” forecast as Fathom's addressable market: it may include unrelated software and overstate the actual beachhead.

**Bottom-up sizing model to complete**

1. Define the first geography and segment (not yet chosen).
2. Count organizations that operate production self-hosted/dedicated vLLM inference and already expose usable Prometheus metrics.
3. Estimate annual contract value from design-partner pricing tests, split by deployment size.
4. Apply serviceability constraints (engine support, deployment model, procurement, support capacity).
5. Report source, date, and low/base/high assumptions for every input.

| Sizing layer | Formula | Required evidence |
|---|---|---|
| TAM | All eligible global organizations × validated annual spend per organization | Sourced organization count, ICP definition, pricing interviews. |
| SAM | TAM subset reachable with initial vLLM + Prometheus + target geography/product | Account list, supported-stack share, procurement constraints. |
| SOM (3–5 years) | SAM accounts realistically obtainable × tested ACV | Sales capacity, conversion assumptions, pilot-to-paid evidence. |

**Investor diligence placeholder:** `[Insert sourced TAM/SAM/SOM after completing the model; if not ready, show this as an open research item rather than a large market number.]`

## Slide 11 — Business model and go-to-market hypotheses

**Potential pricing units to test**

- Per inference cluster / serving deployment.
- Per GPU or model-serving capacity tier.
- Annual self-hosted license with support.
- Hosted control plane only if customer security requirements permit it.

No price, willingness-to-pay result, or packaging decision is documented. Do not state any as selected.

**Proposed first go-to-market motion**

1. Recruit 3–5 design partners from AI startups and ML platform teams operating vLLM.
2. Conduct a baseline workflow interview and capture their normal investigation time.
3. Run Fathom in read-only mode on controlled incidents and, if approved, historical windows.
4. Compare diagnosis, abstention, evidence usefulness, and time-to-confirmation with the customer's current workflow.
5. Convert only where a buyer confirms value and agrees to a paid pilot or annual contract.

**Pilot success measures**

- Diagnosis Top-1 / Top-3 on labeled real incidents, reported per incident class.
- False-positive, missed-detection, and abstention rates.
- Time from incident-window selection to engineer-confirmed cause (not just API response time).
- Evidence usefulness rating and verification completion.
- Setup time, missing-signal rate, and operator/security objections.
- Paid conversion or renewal intent, separately from product usage.

## Slide 12 — Roadmap: what must be proven next

| Phase | Deliverable | Exit evidence |
|---|---|---|
| 1. Benchmark integrity | Freeze core scenarios; verify fault labels, metrics, and report calculations; add healthy oscillation/drift and isolated prefill cases. | Reproducible report with clear status definitions and no label leakage. |
| 2. Diagnosis quality | Fix known prompt-burst and KV/queue confusion; evaluate abstention and root-cause accuracy by scenario. | Frozen validation results, with limitations disclosed. |
| 3. Real vLLM validation | Run controlled faults against a supported vLLM version with Prometheus; check metric availability and real histogram behavior. | Reproducible real-GPU investigation evidence and documented unsupported signals. |
| 4. Design-partner pilot | Self-hosted setup, safe credential/network model, feedback workflow, time-to-confirmation measurement. | Signed pilot, customer-approved success criteria, and references if allowed. |
| 5. Production readiness | Security review, versioned integrations, reliability/observability, onboarding, persistence and UI decisions. | Operational requirements met for a paid deployment. |

Do not make dashboard polish, broad SGLang support, autonomous remediation, or additional telemetry sources the next milestone until the core vLLM investigation is useful to a design partner.

## Slide 13 — Risks and mitigation

| Risk | Why it matters | Near-term mitigation |
|---|---|---|
| Root-cause classification quality | Latest simulation Top-1 is 50.8%; prompt-burst identification is 0%. | Treat diagnosis quality as the core engineering objective; improve specific evidence and abstention. |
| Simulation-to-production gap | Synthetic CPU simulator is not a GPU, vLLM runtime, or customer traffic. | Validate on real vLLM with known injected faults before external performance claims. |
| Sparse/coarse telemetry | Scrape intervals and absent metrics can hide or blur incidents. | Measure sensitivity by scrape interval; disclose missing signals and confidence limits. |
| Heterogeneous/multi-model deployments | Aggregation across replicas/models can obscure localized faults. | Scope by model and instance labels; test multi-model and per-pod cases. |
| Incumbent product expansion | Datadog, New Relic, Grafana and SRE agents continue adding AI investigation features. | Win narrowly on inference-specific diagnosis, deployment constraints, and measured workflow value. |
| Trust and security | Prometheus endpoint access and telemetry handling are sensitive. | Keep collection read-only; document auth/TLS/network requirements; complete threat/security review before production. |
| No customer validation yet | The team may build a technically interesting product without willingness to pay. | Prioritize design-partner discovery and paid-pilot tests ahead of broad feature work. |

## Slide 14 — Team and ask

### Team

- **Founder(s):** `[Name, role, relevant experience, commitment]`
- **Technical fit:** The project is being built with Go, Python, Docker, and Prometheus; founder biography and operating experience should be added by the founder.
- **Advisors / domain access:** `[Names or “seeking”]`

Do not include education, prior employers, customer relationships, or domain credentials unless verified and approved by the founder.

### Ask (complete before presenting)

- **Program / capital sought:** `[Incubator, grant, or funding amount]`
- **Runway / milestone period:** `[X months]`
- **Use of funds:** `[Real-vLLM validation, design-partner pilots, security/productization, founder runway]`
- **Milestones funded:** `[e.g., validated live diagnosis, N design partners, first paid pilot]`
- **Non-cash needs:** GPU test access, vLLM operator introductions, inference infrastructure advisors.

**Suggested close:** “We are seeking support to validate the product against real inference incidents and establish whether teams will pay for trustworthy, inference-specific investigations—not to scale an unvalidated autonomous SRE platform.”

---

## Appendix A — Metrics and claim discipline

### Supported statements from current evidence

- The product is designed as a read-only diagnosis layer over Prometheus, not a metric store.
- The repository includes a Go investigation backend and Python inference simulator.
- The documented external integration targets real vLLM metrics, but live correctness is explicitly a separate validation step in [EXTERNAL_INTEGRATION.md](./EXTERNAL_INTEGRATION.md).
- The latest cited simulator evaluation has 150 completed trials over five scenario groups.
- In the latest repeat run, binary fault detection recall was reported as 100%, healthy determined-incident false-positive rate as 0%, overall Top-1 diagnosis accuracy as 50.8%, and Top-3 as 75.0%.
- The benchmark report itself cautions that synthetic results do not validate real-world performance.

### Unsupported until new evidence is collected

- Customer count, active users, revenue, ARR, retention, pipeline, signed pilots.
- Production incident accuracy, production false-positive rate, customer MTTR reduction, or customer ROI.
- Product-market fit, willingness to pay, competitor pricing advantage, or market share.
- Live GPU benchmarks, SGLang support, verified DCGM/Kubernetes integration.
- Filed/granted patents or legal exclusivity.

## Appendix B — Sources

### Internal product and evaluation documents

- [PRODUCT_BRIEF.md](./PRODUCT_BRIEF.md) — product thesis, target users, KPIs and non-goals.
- [ARCHITECTURE.md](./ARCHITECTURE.md) — intended system and component design.
- [EXTERNAL_INTEGRATION.md](./EXTERNAL_INTEGRATION.md) — implemented configuration/API behavior and live-validation checklist.
- [TECHNICAL_RESEARCH.md](./TECHNICAL_RESEARCH.md) — inference metrics, engine signals, and original competitor map.
- [OPEN_QUESTIONS.md](./OPEN_QUESTIONS.md) — product assumptions and technical unknowns.
- [PHASE_4C_AUDIT.md](./PHASE_4C_AUDIT.md) — evaluation/diagnosis design issues and proposed mitigations; read status carefully.
- [eval_run_4c2_core_repeat/report.md](../eval_run_4c2_core_repeat/report.md) — latest cited 150-trial simulation report.
- [eval_run_4c2_core_repeat/evaluation_summary.json](../eval_run_4c2_core_repeat/evaluation_summary.json) — machine-readable scenario metrics.
- [PATENT_STRATEGY.md](./PATENT_STRATEGY.md) — draft strategy only; not legal advice or proof of a filing.

### Public competitor product pages

Pages accessed 20 Dec 2026. Vendor descriptions and results are self-published and not independently audited here.

- [Datadog Agent Observability](https://www.datadoghq.com/products/ai/agent-observability/)
- [New Relic AI Observability](https://newrelic.com/platform/ai-observability)
- [Grafana Cloud AI Observability](https://grafana.com/products/cloud/ai-observability/)
- [Langfuse documentation](https://langfuse.com/docs)
- [Resolve AI](https://resolve.ai/)
- [Cleric](https://cleric.ai/)
- [Komodor](https://komodor.com/)

## Appendix C — One-minute version

“Fathom is an early-stage investigation layer for AI inference operations. It reads a team's existing Prometheus telemetry, compares the incident with a baseline, and returns deterministic evidence and next checks for issues such as vLLM queueing and KV-cache pressure. In our latest 150-trial synthetic evaluation, incident detection was strong, but root-cause accuracy was only 50.8% Top-1 and prompt-burst diagnosis remains unsolved; these are not production results. We are looking for design partners and support to validate against real vLLM incidents, improve diagnosis quality, and test willingness to pay. We are not claiming customer traction, production MTTR reduction, or a quantified TAM until we have the evidence.”
