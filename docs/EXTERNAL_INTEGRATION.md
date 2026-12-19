# Fathom — External Integration Guide

Connect Fathom to a real vLLM V1 inference server through Prometheus.

Every environment variable, route, and field documented here exists in the
current implementation. No API routes or configuration fields are invented.
Where a capability (model discovery, metric-availability preflight) is not a
dedicated Fathom endpoint, this guide says so and gives the exact command that
performs it against Prometheus directly.

---

## Prerequisites

| Component      | Requirement                                                        |
|----------------|--------------------------------------------------------------------|
| vLLM V1        | Running on a GPU machine, exposing Prometheus metrics at `/metrics` |
| Prometheus     | A single-instance Prometheus that scrapes the vLLM endpoint        |
| Fathom backend | Go binary running with the correct environment variables           |
| PostgreSQL     | Optional — Fathom boots and serves investigations without persistence when the DB is unreachable |

---

## 1. Obtain a running vLLM V1 endpoint

vLLM V1 exposes Prometheus metrics at `http://<gpu-host>:<port>/metrics`.
Metrics are enabled by default; no extra flag is required.

Verify the endpoint is serving vLLM series:

```bash
curl -s http://<gpu-host>:<port>/metrics | grep 'vllm:num_requests_running'
# Expected: a line like
# vllm:num_requests_running{engine="0",model_name="llama-3-70b"} 3
```

Note the `model_name` label value — this is the value you will use for
`VLLM_MODEL` in Fathom's configuration (step 4).

If you are starting vLLM yourself, the minimal server command is:

```bash
python -m vllm.entrypoints.openai.api_server \
  --model <model-name-or-hf-id> \
  --port 8000 \
  --host 0.0.0.0
```

---

## 2. Expose vLLM Prometheus metrics to Prometheus

No additional exporter is needed. vLLM's `/metrics` endpoint is
Prometheus-native. Add a scrape job to your `prometheus.yml`:

```yaml
# prometheus.yml (live deployment) — separate from the repo's simulator config
global:
  scrape_interval: 15s
  evaluation_interval: 15s

scrape_configs:
  - job_name: 'vllm-live'
    static_configs:
      - targets: ['<gpu-host>:<port>']   # e.g. 10.0.1.5:8000
        labels:
          service: 'vllm-inference'
```

> The repository ships `prometheus/prometheus.yml`, which only defines the
> simulator job (`vllm-simulator` → `simulator:8000`). For a live deployment
> you use a config with the scrape target above — the repo does not ship a
> live example, so create one.

Reload without restarting:

```bash
curl -X POST http://<prometheus-host>:9090/-/reload
```

Confirm vLLM series are visible:

```bash
curl -s 'http://<prometheus-host>:9090/api/v1/query' \
     -G --data-urlencode 'query=vllm:num_requests_running'
# Expected: status "success" with ≥1 result carrying model_name and engine labels
```

---

## 3. Keep Prometheus private (recommended topology)

Fathom only needs HTTP access to the Prometheus query API. Do **not** expose
Prometheus publicly. If Fathom runs on a different machine than Prometheus,
carry the connection over an SSH tunnel instead of opening a firewall port:

```bash
# On the machine where Fathom runs:
ssh -N -L 9090:localhost:9090 user@remote-host
# Prometheus stays bound to localhost on the remote host; only this SSH
# session moves traffic. Fathom then uses PROMETHEUS_URL=http://localhost:9090
```

See `docs/REMOTE_DEPLOYMENT.md` for the full topology, alternatives, and the
"same-machine vs. separate-machine" trade-offs.

---

## 4. Configure Fathom to connect to Prometheus

Only these environment variables affect how Fathom reaches a live deployment
(`internal/config/config.go`):

| Variable            | Default                                            | Meaning                                                        |
|---------------------|----------------------------------------------------|----------------------------------------------------------------|
| `PROMETHEUS_URL`    | `http://localhost:9090`                           | Base URL of the Prometheus HTTP API.                           |
| `VLLM_MODEL`        | *(empty)*                                          | Model-identity value (`model_name`) to scope all queries to.  |
| `ANOMALY_THRESHOLD` | `50.0`                                             | % deviation vs. baseline treated as significant.               |
| `DATABASE_URL`      | `postgres://fathom:fathom_dev_password@localhost:5432/fathom_db?sslmode=disable` | Postgres DSN for persistence. Always has a non-empty default, so Fathom always *attempts* a DB connection; if unreachable it logs a warning and runs without persistence. |
| `PORT`              | `8080`                                             | Port Fathom listens on.                                        |

`VLLM_MODEL` is **required when the deployment serves more than one model**.
When it is empty and Prometheus shows several `model_name` values, an
investigation fails fast with an actionable ambiguity error (step 7) rather
than averaging unrelated models together. Single-model deployments work with
it left empty.

Run locally (no Docker required):

```bash
export PROMETHEUS_URL=http://localhost:9090        # or the remote host
export VLLM_MODEL=llama-3-70b                       # only if multi-model
unset DATABASE_URL                                   # or set for persistence

go run ./cmd/fathom
```

Or via a single container:

```bash
docker run --rm \
  -e PROMETHEUS_URL=http://<prometheus-host>:9090 \
  -e VLLM_MODEL=llama-3-70b \
  -p 8080:8080 \
  fathom-backend:latest
```

> Note: `BASELINE_WINDOW` and `SCRAPE_STEP_SECONDS` are read from the
> environment but are **not currently consumed** by the engine — the
> baseline window is derived from the incident window length, and the query
> step is fixed at 5 seconds. Setting them today has no effect.

---

## 5. Verify Fathom connectivity

```bash
curl http://localhost:8080/healthz
# Expected:
# {
#   "status": "ok",          # "degraded" if any dependency is down
#   "prometheus": true,      # Fathom reached the Prometheus query API
#   "postgres": false,       # true only if DATABASE_URL is set and reachable
#   "time": "..."
# }
```

`"prometheus": true` proves Fathom can reach and query the Prometheus
instance. It does **not** prove vLLM metrics are present, and it does not
prove diagnosis works. Those are separate checks in steps 6–7.

---

## 6. Discover available models

There is no dedicated Fathom model-discovery endpoint. Discovery is done
against Prometheus directly, using the same metric Fathom's collector probes:

```bash
# Distinct served models = distinct model_name values on this series.
curl -s 'http://<prometheus-host>:9090/api/v1/query' \
     -G --data-urlencode 'query=vllm:num_requests_running' \
  | grep -o '"model_name":"[^"]*"' | sort -u
```

- **Single value returned** → you can leave `VLLM_MODEL` empty, or set it to
  that value.
- **Multiple values returned** → you **must** set `VLLM_MODEL` to the one you
  want to investigate and restart Fathom. If you investigate without setting
  it, Fathom returns a 422 whose message lists the discovered models and tells
  you exactly which `VLLM_MODEL` value to set (see step 7).

If the list is empty, Prometheus has not yet scraped vLLM (wait one scrape
interval) or the vLLM target is down — check the Prometheus target page.

---

## 7. Metric-availability preflight

Fathom degrades gracefully: any signal that has no series in the window is
silently skipped (absent ≠ error). Before a real investigation, confirm the
metrics you actually care about are present, so a 422 "no incident-window
telemetry" later isn't a surprise. Query each metric in Prometheus over a
recent window:

```bash
for m in \
  'vllm:time_to_first_token_seconds_bucket' \
  'vllm:request_time_per_output_token_seconds_bucket' \
  'vllm:num_requests_waiting' \
  'vllm:num_requests_running' \
  'vllm:kv_cache_usage_perc' \
  'vllm:num_preemptions_total' \
  'vllm:request_success_total'; do
  n=$(curl -s "http://<prometheus-host>:9090/api/v1/query" \
        -G --data-urlencode "query=$m" \
      | grep -c '"metric"')
  echo "$m -> $n series"
done
```

Interpretation:

- `n ≥ 1` → the metric is present and scrapable. For the two latency
  metrics, Fathom reads the classic histogram series
  `<base>_bucket`/`<base>_sum`/`<base>_count` (`internal/collector/histogram.go`),
  so you preflight the `<base>_bucket` series shown above; a `_bucket` count
  of ≥1 is the signal. (These are classic cumulative-bucket histograms, not
  the newer Prometheus native-histogram format.)
- `n = 0` → the metric is absent from this deployment. The investigation will
  simply omit that signal. `num_preemptions_total` in particular may be absent
  if vLLM was not running under preemption; its absence is not an error.
  Note that the name `vllm:num_preemptions_total` is derived from vLLM V1's
  metric declarations but has **not yet been verified against a live vLLM
  endpoint** — if this probe returns 0 series, first confirm the exact metric
  name your vLLM version actually emits before concluding preemption telemetry
  is unavailable.
- **Zero-valued vs. absent:** a metric that is *present but reads 0* is
  different from one that is *absent*. A present zero counter yields a flat
  0 delta series (real observation); an absent metric produces no series at
  all and is dropped from the diagnosis. This preflight tells you which
  case you are in.

A passing preflight does **not** prove diagnosis works. It proves metric
availability only.

---

## 8. Generate a real inference workload

Investigations compare an incident window to the immediately-preceding
baseline window, both drawn from Prometheus. You need real requests in the
incident window, otherwise there is nothing to diagnose. Send traffic to the
vLLM OpenAI-compatible endpoint:

```bash
for i in $(seq 1 20); do
  curl -s http://<gpu-host>:<port>/v1/completions \
    -H 'Content-Type: application/json' \
    -d '{"model":"<model-name>","prompt":"Write a short poem about infrastructure reliability.","max_tokens":64,"temperature":0.7}' \
    > /dev/null
  sleep 0.5
done
```

Wait at least one Prometheus scrape interval (default 15s) so the requests
appear in vLLM's `/metrics`, then run the next step.

> vLLM exposes `/v1/completions` and `/v1/chat/completions`. If your server
> only enabled chat, use `/v1/chat/completions` with a `messages` array.

---

## 9. Run an investigation

The only investigation route is `POST /api/v1/investigations`
(`internal/api/server.go`). The body requires `service_name` and RFC3339
`start_time` / `end_time`:

```bash
END=$(date -u +%Y-%m-%dT%H:%M:%SZ)
START=$(date -u -d '10 minutes ago' +%Y-%m-%dT%H:%M:%SZ)

curl -s -X POST http://localhost:8080/api/v1/investigations \
  -H 'Content-Type: application/json' \
  -d "{
    \"service_name\": \"vllm-inference\",
    \"start_time\": \"${START}\",
    \"end_time\": \"${END}\"
  }"
```

On success (HTTP 200) the response contains:

```json
{
  "id": "inv-...",
  "investigated_at": "...",
  "window": { "service_name": "vllm-inference", "start": "...", "end": "..." },
  "diagnosis": {
    "likely_cause": "...",
    "confidence": "HIGH|MEDIUM|LOW",
    "summary": "...",
    "findings": [ { "metric_name": "...", "observation": "...", "relevance_type": "SUPPORTS|REFUTES|NEUTRAL", "...": "..." } ],
    "alternatives_considered": [...],
    "recommended_next_steps": [...],
    "verification_steps": [...]
  },
  "signal_deltas": [
    { "key": "ttft_p95_seconds", "baseline_mean": 0.42, "incident_mean": 0.51,
      "baseline_p95": 0.9, "incident_p95": 1.1,
      "pct_change_mean": 21.4, "pct_change_p95": 22.2,
      "z_score": 1.9, "stat_source": "histogram_buckets", "...": "..." }
  ]
}
```

Two 422 outcomes and how to read them:

| `error` text (abbreviated) | Meaning | Fix |
|---|---|---|
| `multiple vLLM models are being served (a, b) and no model is configured. Set VLLM_MODEL=<model> ...` | Multi-model deployment, `VLLM_MODEL` empty. The error **lists the discovered models**. | Set `VLLM_MODEL` to one of the listed values; restart; retry. |
| `no incident-window telemetry available between <start> and <end>` | No vLLM series in that window (wrong time range, wrong model, or metrics never scraped). | Widen the window; confirm the model name matches `model_name`; confirm Prometheus has data for the window. |

**A 200 response is not by itself proof the diagnosis is correct.** It means
Fathom reached Prometheus, found telemetry, and produced an evidence-backed
diagnosis. Judging whether that diagnosis is *right* requires the live
validation in step 10.

---

## 10. Signal catalogue

`GET /api/v1/signals` returns the full catalogue of signals Fathom knows
about, including the three `simulated:*` GPU signals:

```bash
curl -s http://localhost:8080/api/v1/signals
```

On a real vLLM deployment the `simulated:gpu_*` signals will have no series
and are skipped during an investigation (their "SIMULATED" note in the
catalogue is accurate for the local/simulator environment, not for live
vLLM). The vLLM signals (`ttft_p95_seconds`, `tpot_p95_seconds`,
`num_requests_waiting`, `num_requests_running`, `kv_cache_usage_perc`,
`request_success_total`, `num_preemptions_total`) are the live ones.

---

## Live validation checklist

A successful HTTP connection is **not** proof that diagnosis works. Each of
these is a distinct level of success; do not collapse them into one.

| # | Level | Command / check | Passes when |
|---|-------|-----------------|-------------|
| 1 | Prometheus connectivity | `GET /healthz` | `"prometheus": true` |
| 2 | Metric discovery | step 6 query | ≥1 distinct `model_name` returned |
| 3 | Real vLLM metric collection | step 7 preflight | latency, queue, KV-cache, and success metrics each show ≥1 series |
| 4 | Real inference workload | step 8 | you actually generated requests; a fresh `vllm:request_success_total` / TTFT series appears after one scrape |
| 5 | Successful investigation | step 9 | HTTP 200 **and** `diagnosis.findings` is non-empty and references the metrics you expect for the fault you injected |

Only level 5 — with findings that correctly point at the fault you introduced —
demonstrates that diagnosis works against real vLLM. Levels 1–4 are
prerequisites, not proof.

See `docs/REMOTE_DEPLOYMENT.md` for how to run this against a remote GPU
machine.

---

## Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| `healthz` → `"prometheus": false` | `PROMETHEUS_URL` unreachable from the Fathom host (wrong host, missing SSH tunnel, firewall) | Fix the URL; verify the tunnel is up; test `curl $PROMETHEUS_URL/api/v1/query` from the Fathom host |
| step 6 returns no `model_name` | Prometheus not scraping vLLM yet, or target down | Check Prometheus targets; wait a scrape interval; confirm `/metrics` is reachable from Prometheus |
| 422 ambiguity error | Multi-model deployment, `VLLM_MODEL` empty | Set `VLLM_MODEL` to a listed value; restart |
| 422 "no incident-window telemetry" | Empty window, wrong model name, or metrics never scraped | Widen the window; confirm `model_name` matches exactly; confirm Prometheus has data |
| Diagnosis looks wrong | Telemetry present but the fault isn't one of the four modeled hypotheses | Compare `diagnosis.findings` against the actual fault; check `alternatives_considered` |
