# Fathom — Indian Patent Strategy

> **Status**: Draft strategy for discussion — not legal advice.
> **Prepared**: 2026-12-20
> **Scope**: How to frame and file Indian patent application(s) covering the Fathom diagnosis engine and its evaluation harness.
> **Filing authority**: Indian Patent Office, New Delhi (under the CGPDTM, Ministry of IP).

---

## 1. Executive Summary

Fathom contains several genuinely novel, *deterministic* mechanisms that are more defensible under Indian patent law (§3(k), CRI 2025 "technical effect" framework) than the generic "AI SRE agent" category:

1. **The two-stage detection + abstention gate** (`internal/engine/evaluator.go`) — a deterministic three-outcome verdict (NO_INCIDENT / INCIDENT_DETERMINED / INCIDENT_UNDETERMINED) that reduces false-positive rate on healthy workloads from a structural 100% to measured 0.000 (before/after evidence in `docs/PHASE_4C_AUDIT.md` and `eval_run_4c2_core*/report.md`).
2. **Signal-type-aware evidence classification** with per-type criteria: Z-score for raw gauges, %-deviation fallback for pre-aggregated/histogram sources, absolute-rise classification for bounded 0..1 ratios (KV cache), absolute-change floor for counters.
3. **Correlation-family de-duplication** — treating multiple metrics in one physical family as *corroborating* evidence rather than N independent proofs.
4. **Hypothesis scoring with typed refuting evidence** — cross-hypothesis refutation (e.g. running-requests ↓ refutes queue saturation; GPU-temp ↑ refutes KV exhaustion).
5. **Saturation-dwell statistic** — fraction-of-samples-at-capacity for oscillating saturation gauges (preemption-cycle oscillation), a new window statistic.
6. **Provenance-disclosed dual-statistics windowing** — whole-window quantiles from histogram buckets when available, quantile-of-quantiles fallback otherwise, with a `stat_source` field so downstream evidence can be weighted accordingly.
7. **Simulation-based, label-blind evaluation harness** (`internal/eval/*`, `simulator/*`) — a reproducible trial methodology that measures detection delay, Top-K accuracy, and confidence calibration *without leaking the injected-fault label to the diagnoser*.

**Recommended filing plan**: **two** applications in India, each filed provisional-first with the complete specification following within 12 months:
- **Application A** — the core diagnosis method + control-plane system (claims 1–15, see §4).
- **Application B** — the label-blind simulation evaluation methodology (separate, filed ~2–6 weeks later to keep claim sets clean).

Official fees (natural person / DPIIT-recognised startup / small entity class): **~₹5,600 per application** without expedite, **~₹9,600** with expedited examination (filing + examination request). For both applications: **~₹11,200–₹19,200**. With a patent agent, add ~₹25,000–₹60,000 for professional drafting.

---

## 2. Why this is patentable in India (and how to frame it)

### 2.1 The legal hurdle: §3(k) and the CRI 2025 "technical effect" test

Section 3(k) of the Patents Act, 1970 excludes "computer programmes per se" and "mathematical or business methods" — but not all software. The **CRI Guidelines 2025** (issued by the CGPDTM; consolidated High Court and Patent Office jurisprudence) provide the operative framework for examination:

- The examiner must identify the **core problem**, map the **solution**, and test whether the claimed solution produces a **technical effect** — a concrete, measurable improvement to a technical system (here: the telemetry/monitoring/diagnostic pipeline).
- "Per se" in "program per se" is qualified: inventions *ancillary to* or developed upon a computer programme remain patentable.
- The guidelines include a dedicated AI/ML chapter; the consistent test is *technical implementability + technical effect*, not abstract theory.
- Business-method claims are an absolute bar; algorithm/method claims are a *qualified* bar — they survive when they are embedded in, and produce a technical effect on, a technical system.
- The Delhi High Court in *Ferid Allani v. Union of India* (2019) confirmed the test: CRI inventions must demonstrate a "technical effect" or "technical contribution" — e.g. higher speed, reduced memory footprint, or a more efficient technical process — to clear §3(k).

**Framing rule of thumb for this filing**: every claim must read as "improving the behaviour of a telemetry-collection-and-diagnosis system", never as "a method of doing arithmetic" or "a computer program for diagnosing incidents". The improvement must be measurable (FPR reduction, deterministic computation, read-only load, reduced manual correlation).

### 2.2 The documented technical effects available as evidence

The strongest technical-effect evidence is *already in the repository* and should be written into the specification:

| Before (pre-gate) | After (Phase 4C.2 gate) | Source |
|---|---|---|
| Healthy trials: 100% false-positive rate (structural — evaluator always named a cause) | Healthy trials: 0.000 FP rate; 25 correct negatives, 5 honest abstentions | `docs/PHASE_4C_AUDIT.md` §A; `eval_run_4c2_core*/report.md` |
| No abstention state | Three-outcome verdict with disclosed reasons | `evaluator.go:62-68` |

This before/after is exactly the kind of "measurable improvement" the examiner is asked to look for.

### 2.3 Prior-art awareness (do a search before filing)

Known adjacent art to be aware of when drafting claims (do **not** rely on any of these as prior art until a formal novelty search is done):

- General APM/RCA: Datadog Watchdog, New Relic, PagerDuty AIOps — general root-cause ranking, not hypothesis-scoring with typed refutation and abstention.
- Microsoft / Google RCA research: causal-graph-based root-cause analysis (DAG + anomaly detection) — these use learned causal graphs; Fathom's claims should be deliberately contrasted: *deterministic rule scoring with an abstention margin, no learned graph, no LLM*.
- Anomaly-detection-on-time-series literature (STL, Prophet, seasonal-hybrid ESD) — our Z-score vs. moving-window baseline is a standard element; **keep Z-score detection in dependent claims only**, and put the novelty in the *two-stage gate + family de-duplication + abstention margin*.

**Action**: run an espacenet / Google Patents search on `abstention + root cause + time series`, `evidence correlation + monitoring + deterministic`, `false positive + anomaly detection + baseline + incident` before filing. File **first**, then the prior-art knowledge informs the claims you keep or drop.

---

## 3. Filing mechanics in India (2026)

### 3.1 Application type and entity class

- **File provisional first** (Form 2, Part I — description only, no claims required), then the **complete specification** (Form 2, Part II) within **12 months**. Under §3(4) of the Act, if the complete spec is not filed within 12 months of the provisional, the application is deemed abandoned. The provisional locks the priority date cheaply and quickly; it needs only title, background, and a rough description of the two-stage gate + abstention + family de-duplication + saturation-dwell statistic.
- **Entity class**: file as **natural person** (founder) or, better, **DPIIT-recognised startup** if Grafene has DPIIT recognition — the two share the same reduced fee schedule (₹1,600 filing, ₹4,000 examination). If the startup is a private limited company without DPIIT recognition, it falls into the "other" class (₹8,000 filing, ₹20,000 examination) — so DPIIT recognition is a real cost lever.
- **Inventors**: the individual(s) who actually performed the inventive act; the *applicant* can be the company (assignment of the invention by the founders, via a standard inventor-assignment deed).

### 3.2 Key deadlines (from filing/priority date)

| Deadline | Requirement |
|---|---|
| **12 months from provisional** | Complete specification (Form 2 Part II) must be filed or the application is deemed abandoned (§3(4)). |
| **6 months** | Request publication (or auto-publish at 18 months). Early publication speeds up examination start. |
| **18 months** | Application auto-publishes if not requested earlier. |
| **31 months** (for applications filed on/after 15 Mar 2024) | Request examination (Form 18) or the application is **deemed withdrawn** (§11B(4)). |
| **12 months from priority** | PCT or direct national filing in foreign jurisdictions (US, EU, JP, CN, KR) if the product goes global. |

### 3.3 Fee schedule (e-filing, reduced class — natural person / startup / small entity)

| Step | Form | Fee |
|---|---|---|
| Provisional filing (fee based on pages; claims not required) | Form 1 + Form 2 Part I | ₹1,600 |
| Complete specification (within 12 months) | Form 2 Part II | ₹0 |
| Extra claims (>10) | — | ₹320/claim |
| Extra pages (>30) | — | ₹160/page |
| Request for examination | Form 18 | ₹4,000 |
| Expedited examination (optional) | Form 18A | ₹8,000 |
| **Total to grant (per application, no expedite)** | | **~₹5,600** |
| **Total to grant (per application, with expedite)** | | **~₹9,600** |

With a patent agent, add ~₹25,000–₹60,000 for professional drafting and prosecution. **Self-filing is possible but high-risk** for software claims under §3(k); budget for an agent experienced in Indian CRI prosecution.

### 3.4 Grant timeline (realistic)

- First Office Action: typically 18–36 months from filing.
- Grant: 4–6 years from filing for software/algorithm-category inventions is the norm. The 31-month examination deadline and 18-month publication are the only *hard* gates; everything else is examiner-paced.

### 3.5 Secrecy before filing

- **Do not publish, demo, or open-source the core gate/abstention/dwell algorithms** before the priority date is fixed. The repository is private; that is correct.
- India has a 12-month grace period from first public disclosure by the inventor, but it is narrow (limited disclosures, must be claimed in the application) — treat it as a fallback, not a plan.
- If any part of the design has already been shown (conference, blog, open source), file within 12 months of that disclosure and disclose it to the examiner; the claim set should still centre on the elements that were *not* disclosed.

---

## 4. Draft claim architecture — Application A (core diagnosis method)

**Title of invention (proposed)**:
*"Deterministic, evidence-grounded incident-diagnosis system and method for machine-learning inference workloads, with a two-stage detection gate, abstention margin, and correlation-family evidence de-duplication."*

> Title rule: no "system for automatically diagnosing…" marketing tone; keep it a technical description of the mechanism.

### 4.1 Independent Claim 1 (method — primary claim)

A **computer-implemented method** of analysing performance telemetry of a serving-system workload, comprising:

(a) collecting, over a baseline window and a subsequent incident window of equal duration, window statistics for a plurality of telemetry signals, each window statistic derived either (i) from observation-level quantiles computed by aggregating histogram-bucket counters over the window when such counters are available for the signal, or (ii) from step-sample quantiles when only pre-aggregated step gauges are available;

(b) classifying each collected signal's incident-vs-baseline deviation into one of three evidence levels — clear, borderline, none — by signal-type-specific criteria: a Z-score test against the baseline standard deviation for raw observation signals; a percentage-deviation test for pre-aggregated and histogram-derived signals lacking a Z-score; an absolute-level-rise test for bounded 0-to-1 capacity-ratio signals; and an absolute-change floor test for monotonic-counter signals;

(c) grouping the signals into correlation families, such that a plurality of clear signals within one family are counted as a single corroborating evidence item rather than a plurality of independent evidence items;

(d) generating a first verdict **NO_INCIDENT** when no signal reaches at least the borderline level;

(e) when at least one signal reaches the clear or borderline level: scoring a plurality of candidate root-cause hypotheses by weighted summation of supporting, shared, and refuting evidence items, where at least one hypothesis is refuted by an evidence item from a signal that supports a competing hypothesis; and

(f) generating a second verdict **INCIDENT_DETERMINED** identifying the highest-scoring hypothesis, only when the highest-scoring hypothesis exceeds a runner-up hypothesis by at least a configured abstention margin; otherwise generating a third verdict **INCIDENT_UNDETERMINED** with an empty root-cause field and a disclosed reason distinguishing "evidence was borderline" from "leading hypotheses were within the abstention margin";

wherein the method is configured to reduce the false-positive rate of incident detection on healthy workloads without altering the per-hypothesis scoring weights, and each of the three verdicts is fully explainable from the recorded evidence items alone.

> **Drafting note**: the final "wherein" clause is the technical-effect hook — it is what answers the examiner's §3(k) "what does this improve?" question. Keep it measurable and system-facing.

### 4.2 Independent Claim 2 (system claim — mirror of claim 1)

A **computer-implemented system** for incident investigation of a machine-learning inference serving deployment, comprising: a read-only telemetry collector configured to issue range queries against a metrics server without storing high-volume time-series data locally; a two-stage gate and abstention module operating as in claim 1; and a persistence module storing, for each investigation, the verdict, the evidence items, and the disclosed reason for abstention; wherein the system is configured to produce the same verdict for the same telemetry window regardless of the order in which signals are collected.

> The *determinism* property (fixed signal iteration order, documented in `evaluator.go:185-201`) is a concrete technical effect: reproducible audits.

### 4.3 Suggested dependent claims (pick the strongest 8–10)

| # | Element (from the codebase) | Why it is claimable |
|---|---|---|
| 3 | Saturation-dwell statistic: fraction of window samples at/above a signal-specific capacity threshold as the primary saturation probe, in place of mean/percentile, for signals whose gauge oscillates due to resource-release cycles (`stats.go:45-53`, `evaluator.go:626-654`) | New window statistic with a stated physical rationale. |
| 4 | Z-score computed as the incident-window mean deviation from the baseline mean divided by the baseline standard deviation, computed only when the baseline standard deviation exceeds a numerical floor (`stats.go:247-250`) | Guards against near-zero-variance baselines producing unbounded Z; concrete, testable. |
| 5 | Histogram-bucket aggregation across labelled instances with monotonicity clamping and +Inf-bucket reconciliation (`collector/histogram.go`) | Reduces scrape-artifact noise in quantile estimation — a technical effect on the measurement pipeline. |
| 6 | Cross-hypothesis refuting evidence: a single signal can support one hypothesis while refuting a competing one (running-requests ↓ refutes queue saturation; GPU-temp ↑ refutes KV exhaustion) (`evaluator.go:591-608`, `evaluator.go:707-720`) | This is the core of the "typed evidence" novelty; keep it out of the independent claim to leave room to defend. |
| 7 | Model-identity auto-scoping: detection of the backend's model-identity label (`model_name` vs `model`) by probe, with multi-model refusal when no single model is configured (`prometheus.go:59-119`, `investigation.go:88-102`) | Prevents cross-model averaging; a concrete technical effect on query correctness. |
| 8 | The three verdict states and their distinct disclosure semantics: `insufficient_evidence_reason` distinguishing "borderline" from "near-tie" from "partial telemetry" (`evaluator.go:319-343`) | Explainability property; differentiator vs. black-box AIOps. |
| 9 | Read-only operation: the system issues only read queries against an existing metrics server and stores no high-volume time series (`prometheus.go:3-5`, `docs/ARCHITECTURE.md` §6) | A deployment/effect claim — reduces the customer's telemetry-pipeline load; supports the "technical effect" argument. |
| 10 | The evidence-item schema: every recorded finding carries baseline value, incident value, unit, relevance type (SUPPORTS/REFUTES/NEUTRAL) and evidence category (SPECIFIC/SHARED/REFUTING) (`evaluator.go:34-43`) | The structured-evidence format is a concrete data-structure claim. |
| 11 | Deterministic gate ordering: fixed signal iteration order and fixed correlation-family reporting order so the verdict is a pure function of the telemetry window (`evaluator.go:185-201`) | Reproducibility/audit claim. |

> **Do not** put Z-score detection, %-deviation fallback, or baseline-windowing alone in an independent claim — these are standard APM practice and will fail the novelty bar on their own. They belong in dependent claims only, which is exactly the CRI 2025 "qualified bar" pattern: the *combination* is the invention.

---

## 5. Draft claim architecture — Application B (evaluation harness)

**Title (proposed)**:
*"Label-blind, reproducible evaluation methodology and system for deterministic incident-diagnosis engines, using fault-injection simulation without telemetry-label leakage."*

Core novelty: the diagnoser never receives the injected-fault name or expected answer; evaluation is measured by detection delay, Top-K accuracy, confidence calibration, and false-positive rate on healthy trials; the simulation is clearly labelled as synthetic (`simulator/engine.py`, `simulator/main.py:94-101`, `internal/eval/types.go`, `internal/eval/runner.go`).

This is a **method-of-testing** patent — patentable in India when tied to a concrete system (the simulator + trial runner + report generator) and producing a technical effect on the validation pipeline (reproducible, label-free reliability measurement without a live GPU fleet). Keep claims narrow: 6–8 claims.

**Filing order**: file Application A first; file Application B 2–6 weeks later. Because Application B describes the harness used to generate Application A's technical-effect evidence, disclosing it in B does not harm A (A's provisional has priority), but A does not claim B's harness — this keeps the two claim sets independently defensible if one is rejected.

---

## 6. Pre-filing checklist

- [ ] **Novelty search** (espacenet + Google Patents): `abstention + root cause + time series`, `evidence correlation + monitoring + deterministic`, `false positive + anomaly detection + baseline + incident`. Confirm the two-stage gate + family de-duplication + abstention margin combination is not in a known RCA paper or patent.
- [ ] **DPIIT startup recognition** for Grafene (if not already) — reduces filing + examination fees ~5×.
- [ ] **Inventor-assignment deed**: assign the invention to the company applicant; file with Form 1 naming all inventors.
- [ ] **Provisional draft** (Application A): title + background + rough description of the two-stage gate, abstention margin, family de-duplication, saturation-dwell statistic. 8–10 pages, no claims needed.
- [ ] **Complete spec drafting** (within 12 months): 12–18 pages of description + 10–15 claims + 1–2 figures (pipeline diagram already in `docs/ARCHITECTURE.md` §3, redrawn as a flowchart). Include the before/after FPR table from §2.2 of this document as a worked example.
- [ ] **Keep the core gate code private** until the priority date is fixed; the `eval_run_4c2_core*` reports are fine to keep internal — they become specification examples, not public disclosure.
- [ ] **Decide on agent vs. self-file**: for §3(k) software claims, an Indian CRI-experienced agent is strongly recommended; self-filing saves ~₹30,000 but a poorly drafted independent claim 1 is the most expensive mistake in this filing.

---

## 7. What is NOT claimable (and why to leave it out)

- **Generic "use LLM to explain findings"** — the product brief explicitly says *not* to do this; keep it that way. LLM-assisted summarisation is crowded prior art and would weaken the deterministic-framing that is the whole point of this patent.
- **Z-score detection alone, %-deviation fallback alone, baseline-window comparison alone** — standard APM practice; dependent-claim material only.
- **The specific metric names** (`vllm:num_requests_waiting`, etc.) — these are implementation details, not claims; they belong in the specification as embodiments.
- **The Next.js dashboard** — decorative UI is not patentable; the evidence-card rendering is at best a design-patent question, not a utility patent.

---

## 8. Immediate next steps (in order)

1. Run the §6 novelty search (2–3 hours, no lawyer needed).
2. Confirm inventor list and applicant entity (founder individual vs. Grafene company; if company, check DPIIT status).
3. Engage an Indian patent agent experienced in CRI prosecution; hand them this document + `docs/PHASE_4C_AUDIT.md` + `eval_run_4c2_core*/report.md` as the technical-effect evidence pack.
4. File Application A's provisional (Form 2 Part I) as natural person or startup class; file the complete spec within 12 months; request publication at 6 months; file Form 18 within 31 months (or Form 18A to expedite).
5. File Application B (evaluation harness) 4–6 weeks later.
6. Track the 12-month priority window for a PCT or US/EU filing if the product launches globally.
