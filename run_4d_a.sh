#!/bin/bash
# Phase 4D Run A: Core benchmark, seed 42 (independent run #1)
# Frozen config: 30 trials/scenario x 4 core scenarios + 30 healthy; investigation/baseline 2m; threshold 50.0
# Output to a NEW directory so Phase 4B artifacts (eval_run_a_core) are preserved.
set -euo pipefail
cd /home/nmn/Projects/ecosys_grafene/fathom
go run ./cmd/eval -trials=30 -healthy=30 -seed=42 -scenarios=core -out=eval_4d_a_core
