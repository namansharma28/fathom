# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-20T22:38:44+05:30  
**Simulator Version:** 0.1.0  
**Total Trials:** 150  

> **DISCLAIMER:** All results are SIMULATION-BASED. This evaluation uses a synthetic inference simulator, not real GPU hardware or live vLLM runtime. Results do not validate real-world performance.

## Overall Metrics

### A. Binary Incident Detection (Incident vs No-Incident)

| Metric | Value |
|--------|-------|
| Macro Detected Precision | 1.000 |
| Macro Detected Recall | 1.000 |
| Macro Detected F1 | 1.000 |
| Micro Detected Precision | 1.000 |
| Micro Detected Recall | 1.000 |
| Micro Detected F1 | 1.000 |

### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Macro Classified Precision | 0.703 |
| Macro Classified Recall | 0.838 |
| Macro Classified F1 | 0.738 |
| Micro Classified Precision | 0.692 |
| Micro Classified Recall | 0.818 |
| Micro Classified F1 | 0.750 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.600 |
| Overall Top-3 Accuracy | 0.867 |
| False Positive Rate (Healthy) | 0.500 |

## Per-Scenario Metrics

### kv_exhaustion (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 30 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 0 |
| Detected Precision | 1.000 |
| Detected Recall | 1.000 |
| Detected F1 | 1.000 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 19 |
| Classified FP | 6 |
| Classified FN | 5 |
| Classified Precision | 0.760 |
| Classified Recall | 0.792 |
| Classified F1 | 0.776 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.633 |
| Top-3 Accuracy | 0.833 |

| Mean Detection Delay | 3.333054s |
| Median Detection Delay | 3.069932455s |
| P95 Detection Delay | 4.069599238s |
| Confidence Distribution | HIGH: 0, MEDIUM: 19, LOW: 11 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 19 |
| LOW | 0.25 | 0.545 | 11 |

### config_regression (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 30 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 0 |
| Detected Precision | 1.000 |
| Detected Recall | 1.000 |
| Detected F1 | 1.000 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 12 |
| Classified FP | 18 |
| Classified FN | 0 |
| Classified Precision | 0.400 |
| Classified Recall | 1.000 |
| Classified F1 | 0.571 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.400 |
| Top-3 Accuracy | 1.000 |

| Mean Detection Delay | 3.068019446s |
| Median Detection Delay | 3.06801958s |
| P95 Detection Delay | 4.071813209s |
| Confidence Distribution | HIGH: 5, MEDIUM: 25, LOW: 0 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| HIGH | 0.85 | 1.000 | 5 |
| MEDIUM | 0.60 | 1.000 | 25 |

### prompt_burst (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 30 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 0 |
| Detected Precision | 1.000 |
| Detected Recall | 1.000 |
| Detected F1 | 1.000 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 16 |
| Classified FP | 6 |
| Classified FN | 8 |
| Classified Precision | 0.727 |
| Classified Recall | 0.667 |
| Classified F1 | 0.696 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.533 |
| Top-3 Accuracy | 0.733 |

| Mean Detection Delay | 3.336923525s |
| Median Detection Delay | 3.07524471s |
| P95 Detection Delay | 4.072942216s |
| Confidence Distribution | HIGH: 0, MEDIUM: 7, LOW: 23 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 7 |
| LOW | 0.25 | 0.652 | 23 |

### healthy (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 15 |
| Detected TN | 3 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 2.933499828s |
| Median Detection Delay | 3.067619756s |
| P95 Detection Delay | 4.070387059s |
| Confidence Distribution | HIGH: 0, MEDIUM: 8, LOW: 22 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.000 | 8 |
| LOW | 0.25 | 0.682 | 22 |

### queue_spike (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 30 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 0 |
| Detected Precision | 1.000 |
| Detected Recall | 1.000 |
| Detected F1 | 1.000 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 25 |
| Classified FP | 2 |
| Classified FN | 3 |
| Classified Precision | 0.926 |
| Classified Recall | 0.893 |
| Classified F1 | 0.909 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.833 |
| Top-3 Accuracy | 0.900 |

| Mean Detection Delay | 2.765884933s |
| Median Detection Delay | 3.065384001s |
| P95 Detection Delay | 4.067014243s |
| Confidence Distribution | HIGH: 0, MEDIUM: 5, LOW: 25 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 5 |
| LOW | 0.25 | 0.880 | 25 |

## Confusion Matrices

### kv_exhaustion

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 6 | 19 | 0 | 5 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

### config_regression

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 18 | 0 | 0 | 12 |

### prompt_burst

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 16 | 8 | 6 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

### queue_spike

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 25 | 0 | 2 | 3 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 30 | Completed: 30 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident determined): 15 | Healthy Abstentions (undetermined): 12 | Correct Negatives: 3
FP Rate: 0.500

