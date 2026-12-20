#!/bin/bash
# Phase 4D Run C: REPEAT of Run B (Core, seed 123) — reproducibility check.
# Identical settings to run_4d_b.sh; separate output directory.
# (NOTE: run_eval_c.sh in the repo is the holdout/seed-456 run — NOT this run. This script is the 4D repeat-core run.)
set -euo pipefail
cd /home/nmn/Projects/ecosys_grafene/fathom
go run ./cmd/eval -trials=30 -healthy=30 -seed=123 -scenarios=core -out=eval_4d_c_core_repeat
