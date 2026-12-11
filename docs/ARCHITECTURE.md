# Fathom — System Architecture & Component Specification

> **Document**: Architecture Specification  
> **Status**: Final Architectural Design  
> **Backend**: Go (1.23+) Modular Monolith  
> **Simulator**: Python (FastAPI + Prometheus Client)  
> **Frontend**: Next.js 16 (App Router + React 19)  
> **Storage**: PostgreSQL 16  
> **Telemetry Source**: Prometheus API (v1)

---

## 1. High-Level System Architecture

Fathom is designed as a lightweight, modular control plane. It polls or receives metric signals from Prometheus, evaluates anomalous windows, executes evidence-grounded diagnosis routines, and persists structured incident reports into PostgreSQL.

```mermaid
graph TD
    WG[Workload Generator / Fault Injector] -->|HTTP Workload| IS[Inference Simulator / vLLM Engine]
    IS -->|Exposes :8000/metrics| PM[Prometheus Metrics Server]
    
    subgraph Fathom Control Plane [Go Backend Engine]
        API[Gin HTTP API Server]
        QC[Prometheus Query Collector]
        DE[Diagnosis & Hypotheses Engine]
        EC[Evidence Correlator & Baseline Evaluator]
        
        API --> QC
        QC -->|PromQL Range Queries| PM
        QC --> DE
        DE --> EC
    end
    
    EC -->|Persist Findings| DB[(PostgreSQL Database)]
    API -->|Serve Incidents API| UI[Next.js Incident Investigation Dashboard]
```

---

## 2. Component Design & Layer Responsibilities

```
fathom/
├── cmd/
│   └── fathom/             # Go Backend Entrypoint (main.go)
├── internal/
│   ├── api/                # Gin HTTP Router & Handlers (/api/v1/*)
│   ├── collector/          # Prometheus PromQL Client & Time-Series Sampler
│   ├── engine/             # Deterministic Diagnosis & Hypothesis Pipeline
│   │   ├── anomaly.go      # Baseline Z-Score & Quantile Anomaly Detector
│   │   ├── evaluator.go    # Scenario Rule & Hypothesis Evaluator
│   │   └── evidence.go     # Metric Proof & Baseline Comparison Generator
│   ├── store/              # PostgreSQL Database Layer (pgx / SQL queries)
│   └── config/             # Environment Configuration & Integration Settings
├── simulator/              # Independent Python Inference & Fault Simulator
│   ├── main.py             # FastAPI Server & Prometheus Exporter
│   ├── engine.py           # Simulated Prefill/Decode & KV Block Manager
│   ├── faults.py           # Fault Injectors (queue_spike, kv_exhaustion, latency_jitter)
│   └── generator.py        # Synthetic Workload Generator
├── web/                    # Next.js 16 App Router Frontend
│   ├── app/                # UI Pages (/incidents, /incidents/[id], /settings)
│   └── components/         # Recharts / Evidence Cards / Timeline Views
└── docs/                   # Architecture & Product Documentation
```

### 2.1 Go Backend Control Plane (`internal/`)
* **`collector/`**: Communicates with external Prometheus servers over HTTP REST (`/api/v1/query_range`). Fetches step time-series for target vLLM and DCGM metric vectors during incident time windows.
* **`engine/`**: The core diagnostic processor. Executes statistical anomaly detection, compares incident metrics against pre-incident baseline windows, and rates diagnostic hypothesis confidence based on concrete signal proofs.
* **`store/`**: Relational persistence layer for incident records, investigation steps, metric evidence snapshots, baseline models, and telemetry target configurations.
* **`api/`**: RESTful API providing incident creation, manual trigger endpoints, investigation status polling, and evidence retrieval.

### 2.2 Inference Simulator (`simulator/`)
* Built in Python (FastAPI) to simulate realistic vLLM engine behavior without requiring physical GPU hardware during initial development.
* Simulates PagedAttention KV cache allocation, prefill phase prompt token delays, decode phase autoregressive token generation, and queueing dynamics.
* Includes a built-in **Fault Injector** to trigger reproducible incident scenarios (queue backpressure, KV memory exhaustion, thermal throttling).

### 2.3 Web Dashboard (`web/`)
* Next.js 16 App Router interface focused purely on evidence presentation:
  * **Incident Timeline**: Correlated timeline of events, metric threshold breaches, and deployment markers.
  * **Evidence Cards**: Clear visual side-by-side comparison of baseline vs. incident metrics with confidence percentages.
  * **Next Steps & Verification**: Actionable recommendations for engineers to resolve the issue.

---

## 3. Diagnosis Engine Pipeline

```
                       DIAGNOSIS ENGINE PIPELINE
                       
 [ Trigger Incident Window ] (Manual or Threshold Alert)
              │
              ▼
   1. Fetch Time-Series Data (Prometheus Query Collector)
      - Incident Window (t_start to t_end)
      - Baseline Window (t_start - 1h to t_start)
              │
              ▼
   2. Compute Statistical Metrics (Baseline Evaluator)
      - Mean, P50, P95, P99, Max, StdDev for each metric
      - Calculate Delta % & Z-Score deviation
              │
              ▼
   3. Evaluate Diagnostic Hypotheses (Rule Engine)
      - Hypothesis A: Request Queue Saturation (TTFT ↑ + Queue Depth ↑)
      - Hypothesis B: Large Prompt Prefill Delay (TTFT ↑ + Prompt Tokens ↑ + Queue Depth ≈ 0)
      - Hypothesis C: KV Cache Exhaustion (TPOT ↑ + Swapped Requests ↑ + KV Cache > 95%)
              │
              ▼
   4. Correlate Evidence & Rank Confidence
      - Map each metric delta to supporting/refuting proof points
      - Assign Confidence Score (High / Medium / Low)
              │
              ▼
   5. Output Structured Investigation Result -> Store in PostgreSQL
```

---

## 4. PostgreSQL Relational Schema

```sql
-- Incidents Table
CREATE TABLE IF NOT EXISTS incidents (
    id VARCHAR(64) PRIMARY KEY,
    title VARCHAR(255) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'open', -- 'open', 'investigating', 'resolved'
    severity VARCHAR(32) NOT NULL DEFAULT 'medium', -- 'critical', 'high', 'medium', 'low'
    service_name VARCHAR(128) NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Investigation Results Table
CREATE TABLE IF NOT EXISTS investigations (
    id VARCHAR(64) PRIMARY KEY,
    incident_id VARCHAR(64) NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    likely_cause VARCHAR(255) NOT NULL,
    confidence VARCHAR(32) NOT NULL, -- 'HIGH', 'MEDIUM', 'LOW'
    summary TEXT NOT NULL,
    executed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Evidence Items Table (Concrete Telemetry Proofs)
CREATE TABLE IF NOT EXISTS evidence_items (
    id VARCHAR(64) PRIMARY KEY,
    investigation_id VARCHAR(64) NOT NULL REFERENCES investigations(id) ON DELETE CASCADE,
    metric_name VARCHAR(128) NOT NULL,
    observation TEXT NOT NULL,
    baseline_value DOUBLE PRECISION NOT NULL,
    incident_value DOUBLE PRECISION NOT NULL,
    unit VARCHAR(32) NOT NULL,
    relevance_type VARCHAR(32) NOT NULL, -- 'SUPPORTS', 'REFUTES', 'NEUTRAL'
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Recommended Next Steps & Verification Table
CREATE TABLE IF NOT EXISTS recommendations (
    id VARCHAR(64) PRIMARY KEY,
    investigation_id VARCHAR(64) NOT NULL REFERENCES investigations(id) ON DELETE CASCADE,
    step_order INT NOT NULL,
    action_text TEXT NOT NULL,
    verification_query TEXT
);
```

---

## 5. API Boundaries & Contract

### 5.1 Trigger Investigation
* `POST /api/v1/investigations/trigger`
```json
{
  "serviceName": "vllm-llama3-70b",
  "startTime": "2026-12-12T01:00:00Z",
  "endTime": "2026-12-12T01:15:00Z",
  "prometheusUrl": "http://localhost:9090"
}
```

### 5.2 Get Investigation Result
* `GET /api/v1/investigations/:id`
```json
{
  "id": "inv_99812",
  "incidentId": "inc_4410",
  "likelyCause": "Inference Request Queue Saturation",
  "confidence": "HIGH",
  "summary": "Time to First Token (TTFT) increased by 420% due to an unexpected spike in request queue depth while running requests hit max capacity limit.",
  "findings": [
    {
      "metricName": "vllm:num_requests_waiting",
      "observation": "Waiting requests spiked from 0.1 to 45.2 requests average.",
      "baselineValue": 0.1,
      "incidentValue": 45.2,
      "unit": "requests",
      "relevanceType": "SUPPORTS"
    },
    {
      "metricName": "vllm:time_to_first_token_seconds",
      "observation": "P95 TTFT degraded from 120ms to 620ms.",
      "baselineValue": 0.12,
      "incidentValue": 0.62,
      "unit": "seconds",
      "relevanceType": "SUPPORTS"
    }
  ],
  "recommendations": [
    "Scale vllm engine replicas or increase max_num_seqs parameter in config.",
    "Verify frontend request rate limiting / client retry configuration."
  ]
}
```

---

## 6. Security, Privacy & Zero-Capital Deployment Strategy

1. **Read-Only Operation**: Fathom only issues read-only PromQL queries against Prometheus.
2. **Zero Prompt Telemetry**: Fathom does not read or store prompt text or model completions. It analyzes purely numeric metadata (token counts, queue lengths, latency histograms).
3. **Local Containerized Stack ($0 Cost)**: The entire stack (Go Backend, Python Simulator, Prometheus, PostgreSQL, Next.js UI) runs via a single `docker-compose up` command on local development hardware.
4. **Zero-Capital Production Hosting Model**:
   - **Frontend & Serverless Handlers**: Vercel Free Tier hosting under `fathom.grafene.in`.
   - **Database**: Shared Grafene MongoDB Atlas M0 Cluster or Supabase Free Tier PostgreSQL.
   - **Auth**: Centralized Grafene SSO (`signin.grafene.in`) sharing JWT secrets across `.grafene.in` subdomains.
   - **Telemetry Storage Offloading**: Fathom queries the customer's existing Prometheus instance rather than storing high-volume time-series data locally, keeping storage overhead minimal and completely free.
