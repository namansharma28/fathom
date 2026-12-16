// Hypothesis evaluation: deterministic rules mapping observed signal
// deltas to diagnostic conclusions with supporting/refuting evidence.
//
// Rules are derived from the incident scenario specifications in
// docs/INCIDENT_SCENARIOS.md. The engine never receives the injected
// fault name — it only observes collected telemetry.
package engine

import (
	"fmt"

	"github.com/grafene/fathom/internal/collector"
)

// Relevance describes how a finding relates to the diagnosed cause.
type Relevance string

const (
	Supports Relevance = "SUPPORTS"
	Refutes  Relevance = "REFUTES"
	Neutral  Relevance = "NEUTRAL"
)

// Finding is a single evidence-backed observation.
type Finding struct {
	MetricName   string    `json:"metric_name"`
	FriendlyName string    `json:"friendly_name"`
	Observation  string    `json:"observation"`
	Baseline     float64   `json:"baseline_value"`
	Incident     float64   `json:"incident_value"`
	Unit         string    `json:"unit"`
	Relevance    Relevance `json:"relevance_type"`
}

// Hypothesis is a candidate diagnosis evaluated against signal deltas.
type Hypothesis struct {
	Name        string
	Description string
	Confidence  float64 // 0..1
	Findings    []Finding
}

// Diagnosis is the final structured investigation output.
type Diagnosis struct {
	LikelyCause     string    `json:"likely_cause"`
	Confidence      string    `json:"confidence"` // HIGH | MEDIUM | LOW
	Summary         string    `json:"summary"`
	Findings        []Finding `json:"findings"`
	Alternatives    []string  `json:"alternatives_considered"`
	Recommendations []string  `json:"recommended_next_steps"`
	Verification    []string  `json:"verification_steps"`
}

// HypothesisEvaluator evaluates candidate diagnoses against window deltas.
type HypothesisEvaluator struct {
	// AnomalyThreshold is the % mean deviation (vs baseline) treated as significant.
	AnomalyThreshold float64
}

// Evaluate runs all hypotheses over the collected deltas and selects the
// most supported one. Every hypothesis generates findings either way, so
// the report always shows what was checked and what refuted it.
func (e *HypothesisEvaluator) Evaluate(deltas map[collector.SignalKey]DeltaCompare) Diagnosis {
	hypotheses := []Hypothesis{
		e.evalQueueSaturation(deltas),
		e.evalKVCacheExhaustion(deltas),
		e.evalPromptPrefillDelay(deltas),
		e.evalConfigRegression(deltas),
	}

	// Pick the hypothesis with the highest confidence.
	best := hypotheses[0]
	for _, h := range hypotheses[1:] {
		if h.Confidence > best.Confidence {
			best = h
		}
	}

	alternatives := make([]string, 0, len(hypotheses))
	for _, h := range hypotheses {
		if h.Name != best.Name {
			alternatives = append(alternatives, fmt.Sprintf("%s (confidence %.0f%%)", h.Name, h.Confidence*100))
		}
	}

	return Diagnosis{
		LikelyCause:     best.Name,
		Confidence:      confidenceLabel(best.Confidence),
		Summary:         e.buildSummary(best, deltas),
		Findings:        best.Findings,
		Alternatives:    alternatives,
		Recommendations: e.recommendationsFor(best),
		Verification:    e.verificationFor(best),
	}
}

// ---------------------------------------------------------------------
// Scenario A: Queue saturation
// ---------------------------------------------------------------------
func (e *HypothesisEvaluator) evalQueueSaturation(deltas map[collector.SignalKey]DeltaCompare) Hypothesis {
	h := Hypothesis{Name: "Inference Request Queue Saturation", Description: "Requests accumulate because concurrent load exceeds engine admission capacity (max_num_seqs)."}

	queueDelta, queueOK := deltas[collector.SignalQueueDepth]
	ttftDelta, ttftOK := deltas[collector.SignalTTFTP95]
	tpotDelta, tpotOK := deltas[collector.SignalTPOTP95]
	runningDelta, runningOK := deltas[collector.SignalRunningReqs]

	if !queueOK || !ttftOK {
		return h
	}

	score := 0.0

	// Queue depth spiked?
	if (queueDelta.ZScore != nil && *queueDelta.ZScore > 2.0) || queueDelta.PctChangeMean > e.AnomalyThreshold {
		score += 0.35
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_waiting",
			FriendlyName: queueDelta.Friendly,
			Observation:  fmt.Sprintf("Waiting requests rose from %.2f to %.2f (%+.1f%%) — queue backpressure present.", queueDelta.BaselineMean, queueDelta.IncidentMean, queueDelta.PctChangeMean),
			Baseline:     queueDelta.BaselineMean,
			Incident:     queueDelta.IncidentMean,
			Unit:         queueDelta.Unit,
			Relevance:    Supports,
		})
	}

	// TTFT degraded?
	if ttftDelta.PctChangeP95 > e.AnomalyThreshold || (ttftDelta.ZScore != nil && *ttftDelta.ZScore > 2.0) {
		score += 0.35
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose from %.3fs to %.3fs (%+.1f%%) — user-facing latency degraded.", ttftDelta.BaselineP95, ttftDelta.IncidentP95, ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Decode speed unaffected? (distinguishes queueing from compute degradation)
	if tpotOK && absF(tpotDelta.PctChangeMean) < e.AnomalyThreshold {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_per_output_token_seconds",
			FriendlyName: tpotDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TPOT changed only %+.1f%% — decode engine healthy once requests are admitted; delay is upstream queueing.", tpotDelta.PctChangeMean),
			Baseline:     tpotDelta.BaselineP95,
			Incident:     tpotDelta.IncidentP95,
			Unit:         tpotDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Capacity-cut refutation: a serving-config regression (Scenario C) also
	// grows the queue and degrades TTFT — but with reduced admission
	// concurrency, running requests fall *below* baseline while demand-side
	// saturation keeps running at or above baseline. Penalize accordingly.
	if runningOK && runningDelta.IncidentMean < runningDelta.BaselineMean*0.8 {
		score -= 0.40
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_running",
			FriendlyName: runningDelta.Friendly,
			Observation: fmt.Sprintf("Running requests fell from %.1f to %.1f — concurrency was reduced, pointing at a capacity/config change rather than demand saturation.",
				runningDelta.BaselineMean, runningDelta.IncidentMean),
			Baseline:  runningDelta.BaselineMean,
			Incident:  runningDelta.IncidentMean,
			Unit:      runningDelta.Unit,
			Relevance: Refutes,
		})
	}

	h.Confidence = maxF(minF(score, 0.95), 0.0)
	return h
}

// ---------------------------------------------------------------------
// Scenario B: KV cache exhaustion
// ---------------------------------------------------------------------
func (e *HypothesisEvaluator) evalKVCacheExhaustion(deltas map[collector.SignalKey]DeltaCompare) Hypothesis {
	h := Hypothesis{Name: "KV Cache Exhaustion & Request Preemption", Description: "KV cache reaches capacity; requests are swapped/preempted, degrading decode throughput."}

	cacheDelta, cacheOK := deltas[collector.SignalKVCacheUsage]
	tpotDelta, tpotOK := deltas[collector.SignalTPOTP95]
	swapDelta, swapOK := deltas[collector.SignalSwappedReqs]
	preemptDelta, preemptOK := deltas[collector.SignalPreemptions]

	score := 0.0

	// Cache pressure is physically meaningful when the cache *reaches*
	// capacity, even if the window mean is diluted by preemption cycles
	// (each preemption releases a large block allocation, so the mean
	// oscillates below the preempt threshold while P95 pegs at it).
	cacheSaturated := cacheOK && (cacheDelta.IncidentMean > 0.90 || cacheDelta.IncidentP95 > 0.95)
	if cacheSaturated {
		score += 0.30
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:gpu_cache_usage_perc",
			FriendlyName: cacheDelta.Friendly,
			Observation:  fmt.Sprintf("KV cache pressure: mean %.1f%%, P95 %.1f%% during incident (baseline mean %.1f%%) — cache reaching capacity.", cacheDelta.IncidentMean*100, cacheDelta.IncidentP95*100, cacheDelta.BaselineMean*100),
			Baseline:     cacheDelta.BaselineMean,
			Incident:     cacheDelta.IncidentMean,
			Unit:         cacheDelta.Unit,
			Relevance:    Supports,
		})
	}

	if tpotOK && tpotDelta.PctChangeP95 > e.AnomalyThreshold {
		score += 0.30
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_per_output_token_seconds",
			FriendlyName: tpotDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TPOT rose from %.4fs to %.4fs (%+.1f%%) — decode throughput degraded.", tpotDelta.BaselineP95, tpotDelta.IncidentP95, tpotDelta.PctChangeP95),
			Baseline:     tpotDelta.BaselineP95,
			Incident:     tpotDelta.IncidentP95,
			Unit:         tpotDelta.Unit,
			Relevance:    Supports,
		})
	}

	if swapOK && swapDelta.IncidentMean > 0.1 {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_swapped",
			FriendlyName: swapDelta.Friendly,
			Observation:  fmt.Sprintf("Swapped requests averaged %.2f (baseline %.2f) — KV blocks offloaded under memory pressure.", swapDelta.IncidentMean, swapDelta.BaselineMean),
			Baseline:     swapDelta.BaselineMean,
			Incident:     swapDelta.IncidentMean,
			Unit:         swapDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Preemption signal was converted to per-step deltas at collection, so
	// IncidentMean > 0 means preemptions actually occurred during the window.
	if preemptOK && preemptDelta.IncidentMean > 0 {
		score += 0.15
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_preemptions_total",
			FriendlyName: preemptDelta.Friendly,
			Observation:  fmt.Sprintf("Preemptions occurred during the incident window (avg %.2f per step; baseline avg %.2f).", preemptDelta.IncidentMean, preemptDelta.BaselineMean),
			Baseline:     preemptDelta.BaselineMean,
			Incident:     preemptDelta.IncidentMean,
			Unit:         preemptDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Refuting evidence: GPU temperature normal? (rules out thermal throttling)
	if tempDelta, ok := deltas[collector.SignalGPUTemp]; ok && tempDelta.PctChangeMean < 10 {
		h.Findings = append(h.Findings, Finding{
			MetricName:   "simulated:gpu_temperature_celsius",
			FriendlyName: tempDelta.Friendly,
			Observation:  fmt.Sprintf("GPU temperature changed only %+.1f%% — thermal throttling unlikely.", tempDelta.PctChangeMean),
			Baseline:     tempDelta.BaselineMean,
			Incident:     tempDelta.IncidentMean,
			Unit:         tempDelta.Unit,
			Relevance:    Refutes,
		})
	}

	h.Confidence = minF(score, 0.95)
	return h
}

// ---------------------------------------------------------------------
// Scenario B-alternative: large-prompt prefill delay
// ---------------------------------------------------------------------
func (e *HypothesisEvaluator) evalPromptPrefillDelay(deltas map[collector.SignalKey]DeltaCompare) Hypothesis {
	h := Hypothesis{Name: "Large Prompt Prefill Delay", Description: "TTFT rises because incoming prompts are much larger, extending prefill compute, not because of queueing."}

	ttftDelta, ttftOK := deltas[collector.SignalTTFTP95]
	promptDelta, promptOK := deltas[collector.SignalAvgPromptTokens]
	queueDelta, queueOK := deltas[collector.SignalQueueDepth]

	if !ttftOK || !promptOK {
		return h
	}

	score := 0.0

	if promptDelta.PctChangeMean > e.AnomalyThreshold {
		score += 0.40
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:avg_prompt_tokens",
			FriendlyName: promptDelta.Friendly,
			Observation:  fmt.Sprintf("Average prompt tokens rose from %.0f to %.0f (%+.1f%%) — larger prefill workload.", promptDelta.BaselineMean, promptDelta.IncidentMean, promptDelta.PctChangeMean),
			Baseline:     promptDelta.BaselineMean,
			Incident:     promptDelta.IncidentMean,
			Unit:         promptDelta.Unit,
			Relevance:    Supports,
		})
	}

	if ttftDelta.PctChangeP95 > e.AnomalyThreshold {
		score += 0.30
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose %+.1f%% consistent with longer prefill.", ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Refutation: if queue is flat, classic queue saturation is unlikely.
	if queueOK && queueDelta.PctChangeMean < e.AnomalyThreshold {
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_waiting",
			FriendlyName: queueDelta.Friendly,
			Observation:  fmt.Sprintf("Queue depth changed only %+.1f%% — saturation-based queueing is unlikely.", queueDelta.PctChangeMean),
			Baseline:     queueDelta.BaselineMean,
			Incident:     queueDelta.IncidentMean,
			Unit:         queueDelta.Unit,
			Relevance:    Supports,
		})
		score += 0.15
	}

	h.Confidence = minF(score, 0.90)
	return h
}

// ---------------------------------------------------------------------
// Scenario C: configuration / deployment regression
// ---------------------------------------------------------------------
func (e *HypothesisEvaluator) evalConfigRegression(deltas map[collector.SignalKey]DeltaCompare) Hypothesis {
	h := Hypothesis{Name: "Serving Configuration Regression", Description: "A recent deployment or config change reduced engine capacity under unchanged traffic."}

	ttftDelta, ttftOK := deltas[collector.SignalTTFTP95]
	arrivalDelta, arrivalOK := deltas[collector.SignalArrivalRate]
	runningDelta, runningOK := deltas[collector.SignalRunningReqs]

	if !ttftOK {
		return h
	}

	score := 0.0

	if ttftDelta.PctChangeP95 > e.AnomalyThreshold {
		score += 0.30
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose %+.1f%% under sustained load — capacity regression suspected.", ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Refute traffic surge: flat arrival rate means external demand did not change.
	if arrivalOK && absF(arrivalDelta.PctChangeMean) < 20 {
		score += 0.25
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:request_arrival_rate_rps",
			FriendlyName: arrivalDelta.Friendly,
			Observation:  fmt.Sprintf("Request arrival rate changed only %+.1f%% — external traffic surge ruled out.", arrivalDelta.PctChangeMean),
			Baseline:     arrivalDelta.BaselineMean,
			Incident:     arrivalDelta.IncidentMean,
			Unit:         arrivalDelta.Unit,
			Relevance:    Supports,
		})
	}

	if runningOK && runningDelta.IncidentMean < runningDelta.BaselineMean*0.8 {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_running",
			FriendlyName: runningDelta.Friendly,
			Observation:  fmt.Sprintf("Running requests fell from %.1f to %.1f — effective concurrency limit reduced (config change likely).", runningDelta.BaselineMean, runningDelta.IncidentMean),
			Baseline:     runningDelta.BaselineMean,
			Incident:     runningDelta.IncidentMean,
			Unit:         runningDelta.Unit,
			Relevance:    Supports,
		})
	}

	h.Confidence = minF(score, 0.85)
	return h
}

// ---------------------------------------------------------------------
// Output assembly
// ---------------------------------------------------------------------
func (e *HypothesisEvaluator) buildSummary(best Hypothesis, deltas map[collector.SignalKey]DeltaCompare) string {
	if len(best.Findings) == 0 {
		return "No significant signal deviation detected above threshold; telemetry appears within baseline bounds."
	}
	primary := best.Findings[0]
	return fmt.Sprintf("%s — %s Primary evidence: %s", best.Name, best.Description+".", primary.Observation)
}

func (e *HypothesisEvaluator) recommendationsFor(best Hypothesis) []string {
	switch best.Name {
	case "Inference Request Queue Saturation":
		return []string{
			"Scale serving engine replicas or raise max_num_seqs if GPU memory headroom exists.",
			"Apply upstream rate limiting or client-side backoff to reduce burst concurrency.",
			"Inspect recent traffic patterns for retry storms amplifying arrival rate.",
		}
	case "KV Cache Exhaustion & Request Preemption":
		return []string{
			"Increase gpu_memory_utilization if VRAM headroom exists, or reduce max_num_seqs.",
			"Enable prefix/prefix-caching to reuse KV blocks across shared prompt prefixes.",
			"Cap max_model_len or enforce per-request token budgets to limit cache pressure.",
		}
	case "Large Prompt Prefill Delay":
		return []string{
			"Verify recent client changes sending larger prompts or retrieved context.",
			"Consider chunked prefill or prefix caching to amortize long-prompt cost.",
		}
	case "Serving Configuration Regression":
		return []string{
			"Compare current serving config (image tag, max_num_seqs, gpu_memory_utilization) against the last known-good revision.",
			"Roll back to the previous revision and verify latency recovery under identical load.",
		}
	default:
		return []string{"No recommendation: telemetry within expected bounds."}
	}
}

func (e *HypothesisEvaluator) verificationFor(best Hypothesis) []string {
	switch best.Name {
	case "Inference Request Queue Saturation":
		return []string{
			"Confirm vllm:num_requests_waiting returns below 1.0 after mitigation.",
			"Confirm P95 TTFT recovers to baseline within one window.",
		}
	case "KV Cache Exhaustion & Request Preemption":
		return []string{
			"Confirm vllm:num_requests_swapped returns to 0.",
			"Confirm vllm:num_preemptions_total stops advancing.",
		}
	case "Large Prompt Prefill Delay":
		return []string{
			"Confirm avg_prompt_tokens returns to baseline distribution.",
			"Confirm TTFT recovers for typical prompt sizes.",
		}
	case "Serving Configuration Regression":
		return []string{
			"Confirm P95 TTFT returns to baseline after rollback under the same arrival rate.",
			"Confirm num_requests_running recovers to prior concurrency levels.",
		}
	default:
		return []string{"Continue monitoring; no verification required."}
	}
}

func confidenceLabel(c float64) string {
	switch {
	case c >= 0.75:
		return "HIGH"
	case c >= 0.45:
		return "MEDIUM"
	default:
		return "LOW"
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
