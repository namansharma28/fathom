#!/bin/bash
cd /home/nmn/Projects/ecosys_grafene/fathom
# Run C: holdout scenarios separately, 30 trials each, seed 456
go run ./cmd/eval -trials=30 -healthy=0 -seed=456 -scenarios=combined_kv_queue -out=eval_run_c1_holdout_combined
echo "--- holdout combined done, starting partial ---"
go run ./cmd/eval -trials=30 -healthy=0 -seed=456 -scenarios=partial_kv_preemption -out=eval_run_c2_holdout_partial