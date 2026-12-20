#!/bin/bash
# Phase 4D Section 2 — clean environment preparation.
# Recreates the whole stack from CURRENT repo state so the eval harness talks to a
# fresh backend binary and a simulator running current code (no stale container).
set -uo pipefail
cd /home/nmn/Projects/ecosys_grafene/fathom

echo "=== [1/5] go build check (tree must compile) ==="
if ! go build ./... ; then echo "BUILD_FAILED"; exit 1; fi
echo "go build OK"

echo "=== [2/5] recreate stack from current code ==="
# --build forces image rebuilds from current working tree; --force-recreate restarts containers.
docker compose up -d --build --force-recreate prometheus postgres simulator backend 2>&1 | tail -15

echo "=== [3/5] wait for ports (sim 8000, prometheus 9090, api 8080) ==="
for port in 8000 9090 8080; do
  ok=0
  for i in $(seq 1 60); do
    if curl -sf -o /dev/null "http://localhost:${port}/" 2>/dev/null; then ok=1; break; fi
    sleep 2
  done
  if [ "$ok" = "1" ]; then echo "port ${port}: up"; else echo "port ${port}: NOT UP after 120s"; fi
done

echo "=== [4/5] backend health ==="
curl -s http://localhost:8080/health 2>&1 | head -c 400; echo
curl -s http://localhost:8000/health 2>&1 | head -c 400; echo

echo "=== [5/5] container build provenance ==="
docker ps --format '{{.Names}} | {{.Image}}' | grep -E 'fathom'
echo "IMAGE BUILDTIMES:"
for img in fathom-simulator fathom-backend; do
  echo "$img: $(docker image inspect -f '{{.Id}} built={{.Created}}' "$img" 2>/dev/null || echo '<image built inline by compose, no local tag>') "
done
echo "PREPARE_DONE"
