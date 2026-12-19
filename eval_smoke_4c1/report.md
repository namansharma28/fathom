# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-19T04:31:33+05:30  
**Simulator Version:** 0.1.0  
**Total Trials:** 2  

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
| Macro Classified Precision | 1.000 |
| Macro Classified Recall | 1.000 |
| Macro Classified F1 | 1.000 |
| Micro Classified Precision | 1.000 |
| Micro Classified Recall | 1.000 |
| Micro Classified F1 | 1.000 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 1.000 |
| Overall Top-3 Accuracy | 1.000 |
| False Positive Rate (Healthy) | 1.000 |

## Per-Scenario Metrics

### queue_spike (1 trials, 1 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 1 |
| Detected FP | 0 |
| Detected TN | 0 |
| Detected FN | 0 |
| Detected Precision | 1.000 |
| Detected Recall | 1.000 |
| Detected F1 | 1.000 |

#### B. Multiclass Root-Cause Classification

| Metric | Value |
|--------|-------|
| Classified TP | 1 |
| Classified FP | 0 |
| Classified FN | 0 |
| Classified Precision | 1.000 |
| Classified Recall | 1.000 |
| Classified F1 | 1.000 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 1.000 |
| Top-3 Accuracy | 1.000 |

| Mean Detection Delay | 2.044081668s |
| Median Detection Delay | 2.044081668s |
| P95 Detection Delay | 2.044081668s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 1 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 1.000 | 1 |

### healthy (1 trials, 1 completed, 0 errors, 100.0% completion)

#### A. Binary Incident Detection

| Metric | Value |
|--------|-------|
| Detected TP | 0 |
| Detected FP | 1 |
| Detected TN | 0 |
| Detected FN | 0 |
| Detected Precision | 0.000 |
| Detected Recall | 0.000 |
| Detected F1 | 0.000 |

| Mean Detection Delay | 3.039116996s |
| Median Detection Delay | 3.039116996s |
| P95 Detection Delay | 3.039116996s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 1 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 0.000 | 1 |

## Confusion Matrices

### queue_spike

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 1 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 0 | 0 | 0 | 0 | 0 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

## Healthy Operation False Positive Analysis

Trials: 1 | Completed: 1 | Errors: 0 | Completion Rate: 100.0%

False Positives (incident detected): 1 | FP Rate: 1.000

