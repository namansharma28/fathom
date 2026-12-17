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
			MetricName:   "vllm:request_time_per_output_token_seconds",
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

	score := 0.0

	// Cache pressure is physically meaningful when the cache *dwells* at
	// capacity. Preemption cycles oscillate the usage gauge as blocks are
	// released and reclaimed (~0.80 <-> ~0.95 per sample), so the window mean
	// AND the P95 can both land just below absolute thresholds even while the
	// cache has no free blocks for most of the window. The dwell probe —
	// fraction of incident samples at/above 0.90 — measures time-at-capacity
	// directly and is the primary saturation signal; mean/P95 remain as
	// alternative probes for steady-state saturation (they fire when the
	// gauge sits high uniformly, without oscillation).
	cacheSaturated := cacheOK && (cacheDelta.IncidentMean > 0.90 ||
		cacheDelta.IncidentP95 > 0.95 ||
		(cacheDelta.SaturationDwell != nil && *cacheDelta.SaturationDwell >= 0.50))
	if cacheSaturated {
		score += 0.30
		obs := fmt.Sprintf("KV cache pressure: mean %.1f%%, P95 %.1f%% during incident (baseline mean %.1f%%) — cache reaching capacity.", cacheDelta.IncidentMean*100, cacheDelta.IncidentP95*100, cacheDelta.BaselineMean*100)
		if cacheDelta.SaturationDwell != nil {
			obs = fmt.Sprintf("KV cache at/above 90%% capacity for %.0f%% of the incident window (mean %.1f%%, P95 %.1f%%; baseline mean %.1f%%) — cache pinned at capacity with preemption-cycle oscillation.", *cacheDelta.SaturationDwell*100, cacheDelta.IncidentMean*100, cacheDelta.IncidentP95*100, cacheDelta.BaselineMean*100)
		}
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:kv_cache_usage_perc",
			FriendlyName: cacheDelta.Friendly,
			Observation:  obs,
			Baseline:     cacheDelta.BaselineMean,
			Incident:     cacheDelta.IncidentMean,
			Unit:         cacheDelta.Unit,
			Relevance:    Supports,
		})
	}

	// Preemptions are the scheduler's own admission that KV blocks ran out:
	// any non-trivial per-step preemption rate during the incident (vs none
	// at baseline) is direct causal evidence, independent of gauge
	// oscillation. Absence of preemption telemetry is not evidence either
	// way — the finding is simply omitted.
	if preemptDelta, ok := deltas[collector.SignalPreemptions]; ok {
		if preemptDelta.IncidentMean > 0 && preemptDelta.IncidentMean >= preemptDelta.BaselineMean*3 {
			score += 0.15
			h.Findings = append(h.Findings, Finding{
				MetricName:   "vllm:num_preemptions_total",
				FriendlyName: preemptDelta.Friendly,
				Observation: fmt.Sprintf("Scheduler preempted %.2f requests/step during the incident (baseline %.2f) — KV blocks exhausted, requests recomputed.",
					preemptDelta.IncidentMean, preemptDelta.BaselineMean),
				Baseline:  preemptDelta.BaselineMean,
				Incident:  preemptDelta.IncidentMean,
				Unit:      preemptDelta.Unit,
				Relevance: Supports,
			})
		}
	}

	if tpotOK && tpotDelta.PctChangeP95 > e.AnomalyThreshold {
		score += 0.30
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:request_time_per_output_token_seconds",
			FriendlyName: tpotDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TPOT rose from %.4fs to %.4fs (%+.1f%%) — decode throughput degraded.", tpotDelta.BaselineP95, tpotDelta.IncidentP95, tpotDelta.PctChangeP95),
			Baseline:     tpotDelta.BaselineP95,
			Incident:     tpotDelta.IncidentP95,
			Unit:         tpotDelta.Unit,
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
	queueDelta, queueOK := deltas[collector.SignalQueueDepth]

	if !ttftOK {
		return h
	}

	score := 0.0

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

	// Supporting: if queue depth is flat, prefill extension (not queueing) is the likelier cause.
	if queueOK && absF(queueDelta.PctChangeMean) < e.AnomalyThreshold {
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_waiting",
			FriendlyName: queueDelta.Friendly,
			Observation:  fmt.Sprintf("Queue depth changed only %+.1f%% — prefill extension rather than queueing likely.", queueDelta.PctChangeMean),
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

	// Refute a traffic surge using completed-request throughput: if the
	// completed-request rate is roughly flat while latency rose, external
	// demand likely did not change. (Completion rate is NOT arrival rate —
	// this only weakens the surge hypothesis; it is never reported as one.)
	if compDelta, ok := deltas[collector.SignalCompletedReqs]; ok {
		// Per-step delta series: stable traffic keeps step deltas similar.
		if absF(compDelta.PctChangeMean) < 20 {
			score += 0.20
			h.Findings = append(h.Findings, Finding{
				MetricName:   "vllm:request_success_total",
				FriendlyName: compDelta.Friendly,
				Observation:  fmt.Sprintf("Completed-request rate changed only %+.1f%% — external traffic surge unlikely.", compDelta.PctChangeMean),
				Baseline:     compDelta.BaselineMean,
				Incident:     compDelta.IncidentMean,
				Unit:         compDelta.Unit,
				Relevance:    Supports,
			})
		}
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
			"Confirm vllm:kv_cache_usage_perc drops back below the saturation threshold after mitigation.",
			"Confirm the scheduler preemption counter (vllm:num_preemptions, scraped as vllm:num_preemptions_total) stops advancing.",
			"Confirm P95 TPOT recovers once cache pressure clears.",
		}
	case "Large Prompt Prefill Delay":
		return []string{
			"Confirm the vllm:request_prompt_tokens histogram returns to its baseline distribution.",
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
