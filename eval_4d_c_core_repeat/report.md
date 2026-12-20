# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-20T22:47:44+05:30  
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
| Macro Classified Precision | 0.676 |
| Macro Classified Recall | 0.671 |
| Macro Classified F1 | 0.668 |
| Micro Classified Precision | 0.696 |
| Micro Classified Recall | 0.696 |
| Micro Classified F1 | 0.696 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.533 |
| Overall Top-3 Accuracy | 0.767 |
| False Positive Rate (Healthy) | 0.567 |

## Per-Scenario Metrics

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
| Classified TP | 26 |
| Classified FP | 1 |
| Classified FN | 3 |
| Classified Precision | 0.963 |
| Classified Recall | 0.897 |
| Classified F1 | 0.929 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.867 |
| Top-3 Accuracy | 0.900 |

| Mean Detection Delay | 2.768875284s |
| Median Detection Delay | 3.065538585s |
| P95 Detection Delay | 4.070235857s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 0.900 | 30 |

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
| Classified TP | 18 |
| Classified FP | 8 |
| Classified FN | 4 |
| Classified Precision | 0.692 |
| Classified Recall | 0.818 |
| Classified F1 | 0.750 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.600 |
| Top-3 Accuracy | 0.867 |

| Mean Detection Delay | 3.333239304s |
| Median Detection Delay | 3.078626365s |
| P95 Detection Delay | 4.069502661s |
| Confidence Distribution | HIGH: 0, MEDIUM: 18, LOW: 12 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 1.000 | 18 |
| LOW | 0.25 | 0.667 | 12 |

### config_regression (30 trials, 30 completed, 0 errors, 100.0% completion)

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
| Classified TP | 8 |
| Classified FP | 13 |
| Classified FN | 9 |
| Classified Precision | 0.381 |
| Classified Recall | 0.471 |
| Classified F1 | 0.421 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.267 |
| Top-3 Accuracy | 0.700 |

| Mean Detection Delay | 3.067300553s |
| Median Detection Delay | 3.067596907s |
| P95 Detection Delay | 4.071014955s |
| Confidence Distribution | HIGH: 7, MEDIUM: 7, LOW: 16 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| HIGH | 0.85 | 1.000 | 7 |
| MEDIUM | 0.60 | 1.000 | 7 |
| LOW | 0.25 | 0.438 | 16 |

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
| Classified TP | 12 |
| Classified FP | 6 |
| Classified FN | 12 |
| Classified Precision | 0.667 |
| Classified Recall | 0.500 |
| Classified F1 | 0.571 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.400 |
| Top-3 Accuracy | 0.600 |

| Mean Detection Delay | 3.335702236s |
| Median Detection Delay | 3.076986178s |
| P95 Detection Delay | 4.072308339s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 0.600 | 30 |

### healthy (30 trials, 30 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 17 |
| Detected TN | 4 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 2.932675834s |
| Median Detection Delay | 3.066231793s |
| P95 Detection Delay | 4.072259024s |
| Confidence Distribution | HIGH: 0, MEDIUM: 3, LOW: 27 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| MEDIUM | 0.60 | 0.000 | 3 |
| LOW | 0.25 | 0.481 | 27 |

## Confusion Matrices

### queue_spike

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 26 | 0 | 1 | 3 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

### kv_exhaustion

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 8 | 18 | 0 | 4 | 0 |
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
| Serving Configura... | 0 | 13 | 0 | 9 | 8 |

### prompt_burst

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 12 | 12 | 6 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 30 | Completed: 30 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident determined): 17 | Healthy Abstentions (undetermined): 9 | Correct Negatives: 4
FP Rate: 0.567

