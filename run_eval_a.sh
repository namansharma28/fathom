#!/bin/bash
cd /home/nmn/Projects/ecosys_grafene/fathom
go run ./cmd/eval -trials=30 -healthy=30 -seed=42 -scenarios=core -out=eval_run_a_core