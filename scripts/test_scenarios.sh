#!/usr/bin/env bash
# Fathom E2E scenario validation (Milestone 4).
#
# Requires the stack from docker-compose.yml to be running:
#   docker compose up --build -d
#
# For each scenario: reset the simulator, let a healthy baseline accrue in
# Prometheus, inject a fault, then ask Fathom to investigate the incident
# window. The diagnosis must match the injected fault WITHOUT the engine
# ever seeing the fault name.
set -euo pipefail

BACKEND="${BACKEND:-http://localhost:8080}"
SIMULATOR="${SIMULATOR:-http://localhost:8000}"
PROMETHEUS="${PROMETHEUS:-http://localhost:9090}"
BASELINE_SECS="${BASELINE_SECS:-120}"
INCIDENT_SECS="${INCIDENT_SECS:-90}"
SERVICE="${SERVICE:-llama-3-70b}"

fail=0
pass=0

say() { printf '\n\033[1;36m==>\033[0m %s\n' "$*"; }
ok()  { printf '\033[1;32m PASS\033[0m %s\n' "$*"; pass=$((pass+1)); }
bad() { printf '\033[1;31m FAIL\033[0m %s\n' "$*"; fail=$((fail+1)); }

wait_healthy() {
  say "Waiting for stack health"
  for i in $(seq 1 60); do
    if curl -fsS "$BACKEND/healthz" >/dev/null 2>&1; then ok "backend /healthz is ok"; return 0; fi
    sleep 2
  done
  bad "backend did not become healthy"; exit 1
}

# fresh_baseline: reset simulator, optionally wait for a clean baseline window
fresh_baseline() {
  say "Resetting simulator for clean baseline"
  curl -fsS -X POST "$SIMULATOR/faults/reset" -H 'Content-Type: application/json' -d '{}' >/dev/null
  say "Accruing ${BASELINE_SECS}s of healthy baseline telemetry"
  sleep "$BASELINE_SECS"
}

# inject <fault-path> <json>
inject() {
  say "Injecting fault: $1"
  curl -fsS -X POST "$SIMULATOR/faults/$1" -H 'Content-Type: application/json' -d "$2" >/dev/null
}

# investigate <label> <expected-substring>; sleeps INCIDENT_SECS first so the
# fault leaves its mark on telemetry, then queries the just-elapsed window.
investigate() {
  local label="$1" expect="$2"
  say "Letting fault run for ${INCIDENT_SECS}s"
  sleep "$INCIDENT_SECS"

  local end start
  end="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  start="$(date -u -d "-${INCIDENT_SECS} seconds" +%Y-%m-%dT%H:%M:%SZ)"

  say "Investigating $label window $start -> $end"
  local resp
  resp="$(curl -fsS -X POST "$BACKEND/api/v1/investigations" \
    -H 'Content-Type: application/json' \
    -d "{\"service_name\":\"$SERVICE\",\"start_time\":\"$start\",\"end_time\":\"$end\"}")"

  printf '%s' "$resp" | python3 -c '
import json,sys
d = json.load(sys.stdin)
dx = d.get("diagnosis", {})
print("  Likely cause :", dx.get("likely_cause"))
print("  Confidence   :", dx.get("confidence"))
print("  Summary      :", str(dx.get("summary",""))[:120] + "...")
print("  Findings     :")
for f in dx.get("findings", [])[:4]:
    rel = f.get("relevance_type","")
    name = f.get("friendly_name","")
    obs = str(f.get("observation",""))[:90]
    print("    [%-8s] %s: %s" % (rel, name, obs))
alts = "; ".join(dx.get("alternatives_considered", []))
print("  Alternatives :", alts[:140])
'

  if printf '%s' "$resp" | grep -q "$expect"; then
    ok "$label diagnosed as expected: $expect"
  else
    bad "$label expected '$expect' in diagnosis"
  fi
  # keep artifacts for inspection
  echo "$resp" > "e2e-$(echo "$label" | tr ' /' '__').json"
}

wait_healthy

say "Scenario A: Request Queue Saturation"
fresh_baseline
inject "queue_spike" '{"surge_requests": 40, "sustain_rps": 15.0, "sustain_seconds": 180}'
investigate "scenario-A" "Inference Request Queue Saturation"

say "Scenario B: KV Cache Exhaustion"
fresh_baseline
inject "kv_exhaustion" '{"long_context_requests": 14, "sustain_rps": 0.5, "sustain_seconds": 180}'
investigate "scenario-B" "KV Cache Exhaustion"

say "Scenario C: Serving Configuration Regression"
fresh_baseline
inject "config_regression" '{}'
investigate "scenario-C" "Serving Configuration Regression"

say "Result: $pass passed, $fail failed"
exit "$fail"
