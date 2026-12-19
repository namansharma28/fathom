# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-19T21:17:19+05:30  
**Simulator Version:** 0.1.0  
**Total Trials:** 150  

> **DISCLAIMER:** All results are SIMULATION-BASED. This evaluation uses a synthetic inference simulator, not real GPU hardware or live vLLM runtime. Results do not validate real-world performance.

## Overall Metrics

### A. Binary Incident Detection (Incident vs No-Incident)

| Metric | Value |
|--------|-------|
| Macro Detected Precision | 1.000 |
| Macro Detected Recall | 0.992 |
| Macro Detected F1 | 0.996 |
| Micro Detected Precision | 1.000 |
| Micro Detected Recall | 0.992 |
| Micro Detected F1 | 0.996 |

### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Macro Classified Precision | 0.548 |
| Macro Classified Recall | 0.665 |
| Macro Classified F1 | 0.577 |
| Micro Classified Precision | 0.674 |
| Micro Classified Recall | 0.630 |
| Micro Classified F1 | 0.652 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.483 |
| Overall Top-3 Accuracy | 0.717 |
| False Positive Rate (Healthy) | 0.000 |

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
| Classified TP | 13 |
| Classified FP | 17 |
| Classified FN | 0 |
| Classified Precision | 0.433 |
| Classified Recall | 1.000 |
| Classified F1 | 0.605 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.433 |
| Top-3 Accuracy | 1.000 |

| Mean Detection Delay | 2.965917909s |
| Median Detection Delay | 3.064333736s |
| P95 Detection Delay | 4.074080335s |
| Confidence Distribution | HIGH: 0, MEDIUM: 17, LOW: 13 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 17 |
| LOW | 0.25 | 1.000 | 13 |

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

| Mean Detection Delay | 3.13194655s |
| Median Detection Delay | 3.067691445s |
| P95 Detection Delay | 4.069228511s |
| Confidence Distribution | HIGH: 0, MEDIUM: 24, LOW: 6 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.792 | 24 |
| LOW | 0.25 | 1.000 | 6 |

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
| Classified FP | 5 |
| Classified FN | 25 |
| Classified Precision | 0.000 |
| Classified Recall | 0.000 |
| Classified F1 | 0.000 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.000 |
| Top-3 Accuracy | 0.167 |

| Mean Detection Delay | 3.333460057s |
| Median Detection Delay | 3.070245724s |
| P95 Detection Delay | 4.070367711s |
| Confidence Distribution | HIGH: 0, MEDIUM: 4, LOW: 26 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.500 | 4 |
| LOW | 0.25 | 0.115 | 26 |

### healthy (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 28 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 3.167788955s |
| Median Detection Delay | 3.073096835s |
| P95 Detection Delay | 4.064533766s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 1.000 | 30 |

### queue_spike (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 29 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 1 |
| Detected Precision | 1.000 |
| Detected Recall | 0.967 |
| Detected F1 | 0.983 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 26 |
| Classified FP | 0 |
| Classified FN | 4 |
| Classified Precision | 1.000 |
| Classified Recall | 0.867 |
| Classified F1 | 0.929 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.867 |
| Top-3 Accuracy | 0.867 |

| Mean Detection Delay | 2.933285695s |
| Median Detection Delay | 3.062527148s |
| P95 Detection Delay | 4.07744035s |
| Confidence Distribution | HIGH: 7, MEDIUM: 19, LOW: 4 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| HIGH | 0.85 | 1.000 | 7 |
| MEDIUM | 0.60 | 1.000 | 19 |
| LOW | 0.25 | 0.000 | 4 |

## Confusion Matrices

### queue_spike

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 26 | 0 | 0 | 4 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

### kv_exhaustion

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 17 | 13 | 0 | 0 | 0 |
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
| Serving Configura... | 0 | 6 | 0 | 5 | 19 |

### prompt_burst

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 2 | 0 | 0 | 25 | 3 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 30 | Completed: 30 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident determined): 0 | Healthy Abstentions (undetermined): 2 | Correct Negatives: 28
FP Rate: 0.000

