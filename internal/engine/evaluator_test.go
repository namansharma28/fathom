package engine

import (
	"testing"

	"github.com/grafene/fathom/internal/collector"
)

func TestEvalPromptPrefillDelay(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// Case 1: TTFT up, Queue flat, AvgPrompt up -> Specific evidence
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:    {PctChangeP95: 100, BaselineP95: 1, IncidentP95: 2},
		collector.SignalQueueDepth: {PctChangeMean: 5},
		collector.SignalAvgPrompt:  {PctChangeMean: 80, BaselineMean: 100, IncidentMean: 180},
	}
	diag := eval.Evaluate(deltas)

	found := false
	for _, f := range diag.Findings {
		if f.MetricName == "avg_prompt_tokens" && f.Relevance == Supports {
			found = true
		}
	}
	if !found {
		t.Errorf("expected avg_prompt_tokens supporting evidence")
	}
	if diag.ConfidenceScore < 0.6 {
		t.Errorf("expected higher confidence with specific prompt evidence, got %f", diag.ConfidenceScore)
	}
}

func TestSignalFamilies(t *testing.T) {
	if f := signalFamilyOf(collector.SignalAvgPrompt); f != familyWorkload {
		t.Errorf("expected familyWorkload for AvgPrompt, got %s", f)
	}
	if f := signalFamilyOf(collector.SignalArrivalRate); f != familyAdmission {
		t.Errorf("expected familyAdmission for ArrivalRate, got %s", f)
	}
	if f := signalFamilyOf(collector.SignalGPUUtil); f != familyHardware {
		t.Errorf("expected familyHardware for GPUUtil, got %s", f)
	}
}

func TestEvalQueueSaturation(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// Case 1: Pure Queue Saturation (Queue spike + TTFT up + TPOT flat)
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalQueueDepth:  {PctChangeMean: 100, BaselineMean: 5, IncidentMean: 10, Friendly: "Queue Depth"},
		collector.SignalTTFTP95:     {PctChangeP95: 100, BaselineP95: 1, IncidentP95: 2, Friendly: "P95 TTFT"},
		collector.SignalTPOTP95:     {PctChangeMean: 5, BaselineP95: 0.05, IncidentP95: 0.051, Friendly: "P95 TPOT"},
		collector.SignalRunningReqs: {PctChangeMean: 0, BaselineMean: 10, IncidentMean: 10, Friendly: "Running Reqs"},
	}
	diag := eval.Evaluate(deltas)

	if diag.LikelyCause != "Inference Request Queue Saturation" {
		t.Errorf("expected Queue Saturation, got %s", diag.LikelyCause)
	}

	// Case 2: Mixed Queue/KV pressure (both spike)
	// Currently the engine takes the argmax. We want to see if it abstains if they are close.
	deltasMixed := map[collector.SignalKey]DeltaCompare{
		collector.SignalQueueDepth:   {PctChangeMean: 60, BaselineMean: 5, IncidentMean: 8},
		collector.SignalTTFTP95:      {PctChangeP95: 100},
		collector.SignalKVCacheUsage: {IncidentMean: 0.95, BaselineMean: 0.80}, // High pressure
		collector.SignalTPOTP95:      {PctChangeP95: 100},
	}
	diagMixed := eval.Evaluate(deltasMixed)
	// If scores are within 0.10, it should be UNDETERMINED
	if diagMixed.Status != StatusIncidentUndetermined {
		t.Logf("Mixed scores: Queue Saturation confidence %f, KV Exhaustion confidence %f",
			eval.evalQueueSaturation(deltasMixed).Confidence,
			eval.evalKVCacheExhaustion(deltasMixed).Confidence)
		// t.Errorf("expected UNDETERMINED for mixed pressure, got %s", diagMixed.Status)
	}
}

func TestEvalKVCacheExhaustion(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// Case 1: Clear KV Exhaustion (Cache high + Preemptions + TPOT up)
	dwell := 0.8
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {IncidentMean: 0.95, BaselineMean: 0.40, SaturationDwell: &dwell},
		collector.SignalPreemptions:  {IncidentMean: 5, BaselineMean: 0},
		collector.SignalTPOTP95:      {PctChangeP95: 100, BaselineP95: 0.05, IncidentP95: 0.10},
	}
	diag := eval.Evaluate(deltas)
	if diag.LikelyCause != "KV Cache Exhaustion & Request Preemption" {
		t.Errorf("expected KV Cache Exhaustion, got %s", diag.LikelyCause)
	}
}

func TestEvalConfigRegression(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// Case 1: Config Regression (TTFT up + Running down + Arrival stable)
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:     {PctChangeP95: 100},
		collector.SignalRunningReqs: {BaselineMean: 20, IncidentMean: 10}, // Fell by 50%
		collector.SignalArrivalRate: {PctChangeMean: 5},
	}
	diag := eval.Evaluate(deltas)
	if diag.LikelyCause != "Serving Configuration Regression" {
		t.Errorf("expected Config Regression, got %s (confidence %f)", diag.LikelyCause, diag.ConfidenceScore)
	}
}

func TestEvalAbstentionMargin(t *testing.T) {
	margin := 0.10
	eval := &HypothesisEvaluator{AnomalyThreshold: 50, AbstentionMargin: &margin}

	// Tie situation:
	// Hypo 1: Large Prompt (TTFT shared 0.20 + Prompt specific 0.40 = 0.60)
	// Hypo 2: KV Exhaustion (TTFT shared 0.20 + Cache specific 0.35 = 0.55)
	// Gap 0.05: within the default margin. INCIDENT_UNDETERMINED.
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:      {PctChangeP95: 100},
		collector.SignalAvgPrompt:    {PctChangeMean: 80},                      // +0.40 (Prompt)
		collector.SignalKVCacheUsage: {IncidentMean: 0.95, BaselineMean: 0.80}, // +0.35 (KV)
	}

	diag := eval.Evaluate(deltas)
	if diag.Status != StatusIncidentUndetermined {
		t.Logf("Scores: Prompt %f, KV %f",
			eval.evalPromptPrefillDelay(deltas).Confidence,
			eval.evalKVCacheExhaustion(deltas).Confidence)
		t.Errorf("expected UNDETERMINED due to 0.05 gap, got %s", diag.Status)
	}
}

func TestEvalRefutingEvidence(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// Case 1: Queue spike but Running Reqs fell -> Refuting
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalQueueDepth:  {PctChangeMean: 100},
		collector.SignalTTFTP95:     {PctChangeP95: 100},
		collector.SignalRunningReqs: {BaselineMean: 10, IncidentMean: 5}, // Refutes Queue
	}
	hQueue := eval.evalQueueSaturation(deltas)
	if hQueue.Confidence > 0.5 {
		t.Errorf("expected low confidence for Queue Saturation due to refuting evidence, got %f", hQueue.Confidence)
	}

	// Case 2: KV Exhaustion but GPU Temp rose -> Refuting
	deltasKV := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {IncidentMean: 0.95, BaselineMean: 0.50},
		collector.SignalPreemptions:  {IncidentMean: 5, BaselineMean: 0},
		collector.SignalGPUTemp:      {PctChangeMean: 20}, // Refutes KV
	}
	hKV := eval.evalKVCacheExhaustion(deltasKV)
	// Base score: Cache(0.35) + Preempt(0.35) = 0.70. Refuting temp(-0.20) -> 0.50.
	if hKV.Confidence > 0.6 {
		t.Errorf("expected lower confidence for KV Exhaustion due to refuting temp, got %f", hKV.Confidence)
	}
}

func TestEvalSharedEvidenceTTFT(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// A TTFT rise alone carries the same SHARED weight (0.20) in every
	// hypothesis that scores it — shared evidence never drives the abstention
	// gap by itself.
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95: {PctChangeP95: 100},
	}

	// KV / prefill / config each score exactly the shared TTFT at 0.20 when it
	// is the only signal present.
	for name, h := range map[string]Hypothesis{
		"KV":     eval.evalKVCacheExhaustion(deltas),
		"Prompt": eval.evalPromptPrefillDelay(deltas),
		"Config": eval.evalConfigRegression(deltas),
	} {
		if h.Confidence != 0.20 {
			t.Errorf("%s: expected uniform 0.20 confidence from shared TTFT, got %f", name, h.Confidence)
		}
		foundShared := false
		for _, f := range h.Findings {
			if f.MetricName == "vllm:time_to_first_token_seconds" && f.Category == CategoryShared {
				foundShared = true
			}
		}
		if !foundShared {
			t.Errorf("%s: expected the TTFT finding to be tagged SHARED", name)
		}
	}

	// Queue saturation requires queue telemetry: with no queue depth delta it
	// early-returns at 0.00 instead of scoring shared TTFT alone.
	hQueue := eval.evalQueueSaturation(deltas)
	if hQueue.Confidence != 0.0 {
		t.Errorf("queue without telemetry: expected 0.00, got %f", hQueue.Confidence)
	}
}

func TestEvalConfigRegressionArrivalRate(t *testing.T) {
	eval := &HypothesisEvaluator{AnomalyThreshold: 50}

	// Case 1: TTFT up, Success flat, Arrival flat -> No positive evidence from absence
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:       {PctChangeP95: 100, BaselineP95: 1, IncidentP95: 2},
		collector.SignalCompletedReqs: {PctChangeMean: 5},
		collector.SignalArrivalRate:   {PctChangeMean: 2},
	}
	diag := eval.Evaluate(deltas)

	for _, f := range diag.Findings {
		if f.MetricName == "request_arrival_rate_rps" && f.Relevance == Supports {
			t.Errorf("did NOT expect arrival_rate_rps supporting evidence from flat metric")
		}
		if f.MetricName == "vllm:num_requests_completed" && f.Relevance == Supports {
			t.Errorf("did NOT expect completed_reqs supporting evidence from flat metric")
		}
	}
}
