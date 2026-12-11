# Fathom — Implementation Plan & Development Roadmap

> **Document**: Implementation Plan  
> **Status**: Approved Roadmap  
> **Approach**: Iterative, test-driven, backend-first development.

---

## 1. Overview & Strategy

The development of Fathom follows a strict **backend-first, evidence-driven validation strategy**. We build the core Go control plane and Python inference simulator to validate deterministic diagnosis logic before spending time building frontend UI interfaces.

---

## 2. Phased Milestone Breakdown

### Milestone 1: Go Control Plane & Prometheus Collector Foundation
* **Goal**: Build the core Go HTTP backend, Prometheus API client, and basic relational persistence layer.
* **Deliverables**:
  1. `cmd/fathom`: Go application entrypoint with Gin router.
  2. `internal/collector`: PromQL HTTP REST client with support for range queries (`/api/v1/query_range`) and matrix/vector parsing.
  3. `internal/store`: PostgreSQL schema migrations (`incidents`, `investigations`, `evidence_items`) using `pgx`.
  4. Health check and configuration endpoints (`/healthz`, `/api/v1/config`).

### Milestone 2: Python Inference Simulator & Fault Injector
* **Goal**: Build a standalone Python FastAPI service that simulates vLLM engine behavior and exposes metrics via Prometheus.
* **Deliverables**:
  1. `simulator/main.py`: FastAPI application exposing synthetic vLLM metrics endpoint at `:8000/metrics`.
  2. `simulator/engine.py`: Simulates prefill/decode latencies, continuous batching, and KV block allocation.
  3. `simulator/faults.py`: Fault injection endpoints (`POST /faults/queue-spike`, `POST /faults/kv-exhaustion`, `POST /faults/reset`).
  4. `simulator/generator.py`: Synthetic traffic generator simulating Poisson request arrival rates.

### Milestone 3: Deterministic Diagnosis Engine & Baseline Evaluator
* **Goal**: Implement the core logic that correlates telemetry, compares baselines, and evaluates diagnostic hypotheses.
* **Deliverables**:
  1. `internal/engine/anomaly.go`: Statistical baseline comparator (P50/P95/P99, Z-score, percentage delta calculation).
  2. `internal/engine/evaluator.go`: Hypothesis rules for Scenario A (Queueing), Scenario B (KV Cache Exhaustion), and Scenario C (Config Regression).
  3. `internal/engine/evidence.go`: Structuring findings into evidence items with supporting/refuting labels and confidence scores.

### Milestone 4: End-to-End Scenario Validation Suite
* **Goal**: Build automated verification tests that inject faults, trigger investigations, and verify diagnosis accuracy.
* **Deliverables**:
  1. Automated E2E test script (`scripts/test_scenarios.sh` or Go test suite).
  2. Validation of Scenario A (Queueing), Scenario B (KV Exhaustion), and Scenario C (Config Regression).
  3. Benchmarking investigation execution speed (< 5 seconds per investigation).

### Milestone 5: Next.js Incident Investigation Interface
* **Goal**: Build the modern dark-themed Next.js dashboard focused on evidence presentation.
* **Deliverables**:
  1. Next.js 16 App Router setup with Grafene dark mode theme (`#09090b`, `#FF4B33`).
  2. Incident overview page (`/incidents`) showing active and historical investigations.
  3. Investigation detail page (`/incidents/[id]`) with Recharts visual metric cards, baseline comparison tables, and recommended next steps.

---

## 3. Technology Stack & Package Mapping

| Component | Technology | Specific Libraries / Dependencies |
|---|---|---|
| **Backend Core** | Go 1.23+ | `github.com/gin-gonic/gin`<br>`github.com/jackc/pgx/v5`<br>`github.com/prometheus/client_golang` |
| **Simulator** | Python 3.11+ | `fastapi`<br>`uvicorn`<br>`prometheus-client`<br>`pydantic` |
| **Frontend** | Next.js 16 / React 19 | `tailwindcss v4`<br>`framer-motion`<br>`recharts`<br>`lucide-react` |
| **Database** | PostgreSQL 16 | Standard SQL migrations |
| **Orchestration** | Docker Compose | `docker-compose.yml` linking Prometheus, Postgres, Simulator, Control Plane |

---

## 4. Definition of Done (Milestone 1 & 2 Target)

* Executing `docker-compose up` spins up:
  1. Prometheus on `:9090`
  2. Inference Simulator on `:8000`
  3. PostgreSQL on `:5432`
  4. Fathom Go Backend on `:8080`
* Triggering `POST http://localhost:8080/api/v1/investigations/trigger` during a simulated queue spike returns a JSON diagnosis correctly identifying **Scenario A: Request Queue Saturation** with supporting metric evidence.
