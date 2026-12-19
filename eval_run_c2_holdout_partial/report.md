# Fathom Diagnostic Reliability Evaluation Report

**Generated:** 2026-12-18T22:41:22+05:30  
**Simulator Version:** 0.1.0  
**Total Trials:** 30  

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
| Macro Classified Precision | 0.133 |
| Macro Classified Recall | 1.000 |
| Macro Classified F1 | 0.235 |
| Micro Classified Precision | 0.133 |
| Micro Classified Recall | 1.000 |
| Micro Classified F1 | 0.235 |

### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Overall Top-1 Accuracy | 0.133 |
| Overall Top-3 Accuracy | 1.000 |
| False Positive Rate (Healthy) | 0.000 |

## Per-Scenario Metrics

### partial_kv_preemption (30 trials, 30 completed, 0 errors, 100.0% completion)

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
| Classified TP | 4 |
| Classified FP | 26 |
| Classified FN | 0 |
| Classified Precision | 0.133 |
| Classified Recall | 1.000 |
| Classified F1 | 0.235 |

#### Top-K Accuracy (Among Completed Trials)

| Metric | Value |
|--------|-------|
| Top-1 Accuracy | 0.133 |
| Top-3 Accuracy | 1.000 |

| Mean Detection Delay | 3.179674025s |
| Median Detection Delay | 3.047475119s |
| P95 Detection Delay | 4.051102273s |
| Confidence Distribution | HIGH: 0, MEDIUM: 0, LOW: 30 |

#### Confidence Calibration

| Tier | Predicted Prob | Empirical Acc | Count |
|------|----------------|---------------|-------|
| LOW | 0.25 | 1.000 | 30 |

## Confusion Matrices

### partial_kv_preemption

| Actual \ Predicted | Inference Request... | KV Cache Exhausti... | Large Prompt Pref... | No Incident | Serving Configura... |
|---|---|---|---|---|
| Inference Request... | 0 | 0 | 0 | 0 | 0 |
| KV Cache Exhausti... | 18 | 4 | 0 | 0 | 8 |
| Large Prompt Pref... | 0 | 0 | 0 | 0 | 0 |
| No Incident | 0 | 0 | 0 | 0 | 0 |
| Serving Configura... | 0 | 0 | 0 | 0 | 0 |

