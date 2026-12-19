# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-19T18:40:05+05:30  
**Simulator Version:** 0.1.0  
**Total Trials:** 150  

> **DISCLAIMER:** All results are SIMULATION-BASED. This evaluation uses a synthetic inference simulator, not real GPU hardware or live vLLM runtime. Results do not validate real-world performance.

## Overall Metrics

### A. Binary Incident Detection (Incident vs No-Incident)

| Metric | Value |
|--------|-------|
| Macro Detected Precision | 0.000 |
| Macro Detected Recall | 0.000 |
| Macro Detected F1 | 0.000 |
| Micro Detected Precision | 0.000 |
| Micro Detected Recall | 0.000 |
| Micro Detected F1 | 0.000 |

### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Macro Classified Precision | 0.000 |
| Macro Classified Recall | 0.000 |
| Macro Classified F1 | 0.000 |
| Micro Classified Precision | 0.000 |
| Micro Classified Recall | 0.000 |
| Micro Classified F1 | 0.000 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.000 |
| Overall Top-3 Accuracy | 0.000 |
| False Positive Rate (Healthy) | 0.000 |

## Per-Scenario Metrics

### healthy (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 30 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 3.143451005s |
| Median Detection Delay | 3.045193208s |
| P95 Detection Delay | 4.046111395s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 1.000 | 30 |

### queue_spike (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 30 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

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

| Mean Detection Delay | 2.912192647s |
| Median Detection Delay | 3.044683095s |
| P95 Detection Delay | 4.048114639s |
| Confidence Distribution | HIGH: 0, MEDIUM: 3, LOW: 27 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.000 | 3 |
| LOW | 0.25 | 0.000 | 27 |

### kv_exhaustion (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 30 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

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

| Mean Detection Delay | 2.943364227s |
| Median Detection Delay | 3.042570373s |
| P95 Detection Delay | 4.047744481s |
| Confidence Distribution | HIGH: 0, MEDIUM: 8, LOW: 22 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.000 | 8 |
| LOW | 0.25 | 0.000 | 22 |

### config_regression (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 30 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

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

| Mean Detection Delay | 3.110978551s |
| Median Detection Delay | 3.043540313s |
| P95 Detection Delay | 4.049327967s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 0.000 | 30 |

### prompt_burst (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 30 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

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

| Mean Detection Delay | 3.311540289s |
| Median Detection Delay | 3.04636028s |
| P95 Detection Delay | 4.049083423s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 0.000 | 30 |

## Confusion Matrices

### kv_exhaustion

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 16 | 8 | 0 | 0 | 6 |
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
| Serving Configura... | 0 | 0 | 0 | 0 | 30 |

### prompt_burst

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 13 | 7 | 0 | 0 | 10 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

### queue_spike

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 29 | 0 | 0 | 0 | 1 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 30 | Completed: 30 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident determined): 0 | Healthy Abstentions (undetermined): 0 | Correct Negatives: 30
FP Rate: 0.000

