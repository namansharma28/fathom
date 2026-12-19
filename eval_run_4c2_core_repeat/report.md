# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-19T22:03:31+05:30  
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
| Macro Classified Precision | 0.564 |
| Macro Classified Recall | 0.667 |
| Macro Classified F1 | 0.594 |
| Micro Classified Precision | 0.678 |
| Micro Classified Recall | 0.670 |
| Micro Classified F1 | 0.674 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.508 |
| Overall Top-3 Accuracy | 0.750 |
| False Positive Rate (Healthy) | 0.000 |

## Per-Scenario Metrics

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
| Classified TP | 0 |
| Classified FP | 8 |
| Classified FN | 22 |
| Classified Precision | 0.000 |
| Classified Recall | 0.000 |
| Classified F1 | 0.000 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.000 |
| Top-3 Accuracy | 0.267 |

| Mean Detection Delay | 3.333130132s |
| Median Detection Delay | 3.069151988s |
| P95 Detection Delay | 4.0726404s |
| Confidence Distribution | HIGH: 0, MEDIUM: 7, LOW: 23 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.714 | 7 |
| LOW | 0.25 | 0.130 | 23 |

### healthy (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 25 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 2.931754233s |
| Median Detection Delay | 3.06421882s |
| P95 Detection Delay | 4.065772033s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 1.000 | 30 |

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
| Classified TP | 27 |
| Classified FP | 0 |
| Classified FN | 3 |
| Classified Precision | 1.000 |
| Classified Recall | 0.900 |
| Classified F1 | 0.947 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.900 |
| Top-3 Accuracy | 0.900 |

| Mean Detection Delay | 2.770524592s |
| Median Detection Delay | 3.064345004s |
| P95 Detection Delay | 4.072355741s |
| Confidence Distribution | HIGH: 0, MEDIUM: 27, LOW: 3 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 27 |
| LOW | 0.25 | 0.000 | 3 |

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
| Classified TP | 13 |
| Classified FP | 16 |
| Classified FN | 1 |
| Classified Precision | 0.448 |
| Classified Recall | 0.929 |
| Classified F1 | 0.605 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.433 |
| Top-3 Accuracy | 0.967 |

| Mean Detection Delay | 3.334140843s |
| Median Detection Delay | 3.071693897s |
| P95 Detection Delay | 4.072188207s |
| Confidence Distribution | HIGH: 0, MEDIUM: 16, LOW: 14 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 16 |
| LOW | 0.25 | 0.929 | 14 |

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
| Classified TP | 21 |
| Classified FP | 5 |
| Classified FN | 4 |
| Classified Precision | 0.808 |
| Classified Recall | 0.840 |
| Classified F1 | 0.824 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.700 |
| Top-3 Accuracy | 0.867 |

| Mean Detection Delay | 3.068599243s |
| Median Detection Delay | 3.069332786s |
| P95 Detection Delay | 4.072806812s |
| Confidence Distribution | HIGH: 0, MEDIUM: 25, LOW: 5 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.840 | 25 |
| LOW | 0.25 | 1.000 | 5 |

## Confusion Matrices

### queue_spike

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 27 | 0 | 0 | 3 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

### kv_exhaustion

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 16 | 13 | 0 | 1 | 0 |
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
| Serving Configura... | 0 | 5 | 0 | 4 | 21 |

### prompt_burst

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 4 | 0 | 0 | 22 | 4 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 30 | Completed: 30 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident determined): 0 | Healthy Abstentions (undetermined): 5 | Correct Negatives: 25
FP Rate: 0.000

