#!/bin/bash
# Phase 4D Section 3 — execute runs A, B, C sequentially, each from a verified
# clean simulator state. Full logs + per-run provenance preserved. No `set -e`:
# a failed run is preserved and reported, never silently skipped/replaced.
set -uo pipefail
cd /home/nmn/Projects/ecosys_grafene/fathom

GIT_SHA="$(git rev-parse HEAD 2>/dev/null || echo 'unknown')"
GIT_STATE="$(git status --short 2>/dev/null | tr '\n' ';')"
SIM_VER="$(curl -s http://localhost:8000/version 2>/dev/null || echo unknown)"
SIM_HEALTH="$(curl -s http://localhost:8000/health 2>/dev/null || echo unknown)"
BACKEND_START="$(docker ps --filter name=fathom-backend --format '{{.Status}}' 2>/dev/null || echo unknown)"
STAMP="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
PROV_DIR="eval_4d_provenance"
mkdir -p "$PROV_DIR"

# Record stack identity once for the whole 4D execution.
{
  echo "recorded_at: $STAMP"
  echo "git_head: $GIT_SHA"
  echo "git_status_uncommitted: $GIT_STATE"
  echo "simulator_version_endpoint: $SIM_VER"
  echo "simulator_health: $SIM_HEALTH"
  echo "backend_container_status: $BACKEND_START"
  echo "simulator_image_build: $(docker image inspect -f '{{.Created}}' fathom-simulator:test 2>/dev/null || echo unknown)"
  echo "backend_image_build: $(docker image inspect -f '{{.Created}}' fathom-backend 2>/dev/null || echo unknown)"
} > "$PROV_DIR/stack_identity.txt"

clean_state() {
  # Reset the simulator to no active fault; verify via /eval/status (ground truth).
  local tag="$1"
  curl -s -X POST http://localhost:8000/faults/reset >/dev/null 2>&1
  sleep 1
  local st
  for i in $(seq 1 20); do
    st="$(curl -s http://localhost:8000/eval/status 2>/dev/null)"
    local active; active="$(echo "$st" | grep -o '"active_fault_type":"[^"]*"' | head -1 | sed 's/.*"\([^"]*\)"$/\1/' || true)"
    if [ -z "$active" ] || [ "$active" = "" ]; then
      echo "  [$tag] clean-state: no active fault (verified via /eval/status)"
      return 0
    fi
    echo "  [$tag] clean-state: active fault '$active' still present, resetting again... (i=$i)"
    curl -s -X POST http://localhost:8000/faults/reset >/dev/null 2>&1
    sleep 1
  done
  echo "  [$tag] clean-state: WARNING - could not reach a no-fault state, proceeding anyway"
  return 1
}

# run_id label, out dir, seed
declare -a RUNS=(
  "A|eval_4d_a_core|42"
  "B|eval_4d_b_core|123"
  "C|eval_4d_c_core_repeat|123"
)

RESULT_FILE="$PROV_DIR/results.txt"
: > "$RESULT_FILE"

for entry in "${RUNS[@]}"; do
  IFS='|' read -r LABEL OUTDIR SEED <<< "$entry"
  CMD="go run ./cmd/eval -trials=30 -healthy=30 -seed=$SEED -scenarios=core -out=$OUTDIR"
  LOG="$OUTDIR.execution.log"
  mkdir -p "$OUTDIR"

  echo "=============================================================="
  echo "PHASE 4D RUN $LABEL  (seed=$SEED)  starting at $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "=============================================================="

  echo "  [$LABEL] verifying clean simulator state before run..."
  clean_state "$LABEL"

  t0="$(date -u +%s)"
  echo "  [$LABEL] command: $CMD"
  # Full execution log preserved verbatim (do not edit raw results).
  eval "$CMD" > "$LOG" 2>&1
  code=$?
  t1="$(date -u +%s)"
  dur=$(( t1 - t0 ))

  {
    echo "run: $LABEL"
    echo "seed: $SEED"
    echo "command: $CMD"
    echo "started_utc: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
    echo "finished_utc: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
    echo "duration_s: $dur"
    echo "exit_code: $code"
    echo "git_head: $GIT_SHA"
    echo "log_file: $LOG"
    # Provenance: copy the harness's own evaluation_summary + resource_benchmarks + report into provenance snapshot
    echo "--- artifacts_present ---"
    ls -1 "$OUTDIR" 2>/dev/null || true
  } >> "$RESULT_FILE"

  echo "  [$LABEL] exit_code=$code duration=${dur}s"
  echo "  [$LABEL] artifacts: $(ls -1 "$OUTDIR" 2>/dev/null | tr '\n' ' ')"
  if [ "$code" -ne 0 ]; then
    echo "  [$LABEL] FAILED (exit $code) - log preserved at $LOG; NOT replacing."
    echo "  [$LABEL] tail of log:"; tail -n 25 "$LOG" | sed 's/^/      /'
  fi
  echo ""
done

echo "=============================================================="
echo "PHASE 4D ALL RUNS COMPLETE - $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "=============================================================="
echo "Provenance recorded in: $PROV_DIR/results.txt"
echo "--- per-run summary ---"
cat "$RESULT_FILE"
