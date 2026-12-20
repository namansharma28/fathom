#!/bin/bash
# Phase 4D Run B: Core benchmark, seed 123 (independent run #2)
# Frozen config: 30 trials/scenario x 4 core scenarios + 30 healthy; investigation/baseline 2m; threshold 50.0
# Output to a NEW directory so Phase 4B artifacts (eval_run_b_core) are preserved.
set -euo pipefail
cd /home/nmn/Projects/ecosys_grafene/fathom
go run ./cmd/eval -trials=30 -healthy=30 -seed=123 -scenarios=core -out=eval_4d_b_core
