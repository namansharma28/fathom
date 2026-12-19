# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-19T21:43:02+05:30  
**Simulator Version:** 0.1.0  
**Total Trials:** 150  

> **DISCLAIMER:** All results are SIMULATION-BASED. This evaluation uses a synthetic inference simulator, not real GPU hardware or live vLLM runtime. Results do not validate real-world performance.

## Overall Metrics

### A. Binary Incident Detection (Incident vs No-Incident)

| Metric | Value |
|--------|-------|
| Macro Detected Precision | 1.000 |
| Macro Detected Recall | 0.967 |
| Macro Detected F1 | 0.982 |
| Micro Detected Precision | 1.000 |
| Micro Detected Recall | 0.967 |
| Micro Detected F1 | 0.983 |

### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Macro Classified Precision | 0.593 |
| Macro Classified Recall | 0.497 |
| Macro Classified F1 | 0.493 |
| Micro Classified Precision | 0.762 |
| Micro Classified Recall | 0.457 |
| Micro Classified F1 | 0.571 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.400 |
| Overall Top-3 Accuracy | 0.525 |
| False Positive Rate (Healthy) | 0.000 |

## Per-Scenario Metrics

### healthy (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 24 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 2.929647296s |
| Median Detection Delay | 3.061481444s |
| P95 Detection Delay | 4.067607924s |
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

| Mean Detection Delay | 2.765846572s |
| Median Detection Delay | 3.06331336s |
| P95 Detection Delay | 4.069223139s |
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
| Classified FP | 14 |
| Classified FN | 3 |
| Classified Precision | 0.481 |
| Classified Recall | 0.812 |
| Classified F1 | 0.605 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.433 |
| Top-3 Accuracy | 0.900 |

| Mean Detection Delay | 3.330171146s |
| Median Detection Delay | 3.074593262s |
| P95 Detection Delay | 4.06851801s |
| Confidence Distribution | HIGH: 1, MEDIUM: 15, LOW: 14 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| HIGH | 0.85 | 1.000 | 1 |
| MEDIUM | 0.60 | 0.933 | 15 |
| LOW | 0.25 | 0.857 | 14 |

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
| Classified TP | 8 |
| Classified FP | 1 |
| Classified FN | 21 |
| Classified Precision | 0.889 |
| Classified Recall | 0.276 |
| Classified F1 | 0.421 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.267 |
| Top-3 Accuracy | 0.300 |

| Mean Detection Delay | 3.064947194s |
| Median Detection Delay | 3.067587776s |
| P95 Detection Delay | 4.0688475s |
| Confidence Distribution | HIGH: 0, MEDIUM: 17, LOW: 13 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.471 | 17 |
| LOW | 0.25 | 0.077 | 13 |

### prompt_burst (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 26 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 4 |
| Detected Precision | 1.000 |
| Detected Recall | 0.867 |
| Detected F1 | 0.929 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 0 |
| Classified FP | 0 |
| Classified FN | 30 |
| Classified Precision | 0.000 |
| Classified Recall | 0.000 |
| Classified F1 | 0.000 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.000 |
| Top-3 Accuracy | 0.000 |

| Mean Detection Delay | 3.332568476s |
| Median Detection Delay | 3.069240827s |
| P95 Detection Delay | 4.071422836s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 0.000 | 30 |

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
| KV Cache Exhausti... | 14 | 13 | 0 | 3 | 0 |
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
| Serving Configura... | 0 | 1 | 0 | 21 | 8 |

### prompt_burst

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 30 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 30 | Completed: 30 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident determined): 0 | Healthy Abstentions (undetermined): 6 | Correct Negatives: 24
FP Rate: 0.000

