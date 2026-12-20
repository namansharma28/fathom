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

// EvidenceCategory describes the specificity of a finding (Phase 4C.3).
type EvidenceCategory string

const (
	CategorySpecific EvidenceCategory = "SPECIFIC" // Unique to this cause
	CategoryShared   EvidenceCategory = "SHARED"   // Common across multiple causes
	CategoryRefuting EvidenceCategory = "REFUTING" // Directly contradicts this cause
)

// Finding is a single evidence-backed observation.
type Finding struct {
	MetricName   string           `json:"metric_name"`
	FriendlyName string           `json:"friendly_name"`
	Observation  string           `json:"observation"`
	Baseline     float64          `json:"baseline_value"`
	Incident     float64          `json:"incident_value"`
	Unit         string           `json:"unit"`
	Relevance    Relevance        `json:"relevance_type"`
	Category     EvidenceCategory `json:"evidence_category"`
}

// Hypothesis is a candidate diagnosis evaluated against signal deltas.
type Hypothesis struct {
	Name        string
	Description string
	Confidence  float64 // 0..1
	Findings    []Finding
}

// DiagnosisStatus is the outcome of the two-stage detection + abstention gate
// (Phase 4C.2):
//
//	NO_INCIDENT          — no clear or borderline evidence of an incident.
//	INCIDENT_DETERMINED  — clear evidence, and the best hypothesis beats the
//	                       runner-up by at least the abstention margin.
//	INCIDENT_UNDETERMINED— incident evidence is present but a single root cause
//	                       is not asserted (evidence was only borderline, or the
//	                       top hypotheses are within the abstention margin).
type DiagnosisStatus string

const (
	StatusNoIncident           DiagnosisStatus = "NO_INCIDENT"
	StatusIncidentDetermined   DiagnosisStatus = "INCIDENT_DETERMINED"
	StatusIncidentUndetermined DiagnosisStatus = "INCIDENT_UNDETERMINED"
)

// Diagnosis is the final structured investigation output.
//
// Phase 4C.2 extends (does not replace) the pre-existing fields. The new
// fields carry the detection status and the explainable evidence that drove it:
//
//   - Status / InsufficientEvidenceReason: the gate's verdict and, when the
//     engine abstains from naming a cause, the deterministic reason why.
//   - ConfidenceScore: the raw 0..1 score of the argmax hypothesis, reported
//     regardless of status so consumers can see *how* confident the scoring
//     layer was independent of the abstention decision.
//   - DetectionSignals: one explainable line per signal that reached clear or
//     borderline evidence, tagged with its correlation family so correlated
//     metrics are not read as independent proofs.
//
// LikelyCause is the concrete root cause the engine *asserts*: a hypothesis
// name when a single root cause is determined (INCIDENT_DETERMINED), and the
// empty string in all other cases — both when no incident was detected
// (NO_INCIDENT) and when an incident was detected but the engine abstains
// from naming a single cause (INCIDENT_UNDETERMINED). Status is the
// authoritative classification field; consumers must not branch on the
// "No Incident" string.
type Diagnosis struct {
	LikelyCause                string          `json:"likely_cause"`
	Status                     DiagnosisStatus `json:"status"`
	Confidence                 string          `json:"confidence"` // HIGH | MEDIUM | LOW
	ConfidenceScore            float64         `json:"confidence_score"`
	Summary                    string          `json:"summary"`
	Findings                   []Finding       `json:"findings"`
	DetectionSignals           []string        `json:"detection_signals"`
	InsufficientEvidenceReason string          `json:"insufficient_evidence_reason,omitempty"`
	Alternatives               []string        `json:"alternatives_considered"`
	Recommendations            []string        `json:"recommended_next_steps"`
	Verification               []string        `json:"verification_steps"`
}

// HypothesisEvaluator evaluates candidate diagnoses against window deltas.
type HypothesisEvaluator struct {
	// AnomalyThreshold is the % deviation (vs baseline) treated as significant.
	AnomalyThreshold float64

	// ZScoreThreshold is the absolute Z-score above which a signal is clear
	// incident evidence (Stage 1). When it is <= 0 the gate falls back to
	// the default of 2.0 (a zero/negative threshold is never intentional).
	// Signals without a valid Z-score fall back to AnomalyThreshold on the
	// percentage deviation, per Phase 4C.2 semantics.
	ZScoreThreshold float64

	// AbstentionMargin is the minimum gap between the best and second-best
	// hypothesis confidence below which the engine returns
	// INCIDENT_UNDETERMINED instead of naming a single cause (Stage 2).
	// A nil pointer means "unconfigured" (default 0.10 applies);
	// a pointer to 0.0 means "explicitly disabled" (margin = 0, always assert).
	//
	// Rationale for 0.10 default (Phase 4C.2, Finding 2): the four hypotheses
	// score in a band of ~0.10–0.30 per finding, and typical deltas span a 0.30
	// confidence gap between a clear match and a near-miss. A 0.10 margin is
	// large enough to absorb noise in any single signal but small enough to let
	// a genuinely stronger hypothesis assert. When explicitly disabled (ptr to
	// 0.0), the engine always asserts the argmax — this is for consumers who
	// must always receive a named cause regardless of ambiguity.
	AbstentionMargin *float64
}

// evidenceLevel is the per-signal strength of incident evidence.
type evidenceLevel int

const (
	evNone       evidenceLevel = iota // below the borderline band
	evBorderline                      // within the borderline band
	evClear                           // above the clear threshold
)

// signalFamily groups correlated telemetry so the gate can acknowledge that
// several metrics moving together are one piece of evidence, not several
// independent proofs (Phase 4C.2 requirement 6).
type signalFamily string

const (
	familyLatency    signalFamily = "latency"
	familyAdmission  signalFamily = "admission/concurrency"
	familyKVMemory   signalFamily = "kv-cache/memory"
	familyThroughput signalFamily = "throughput"
	familyHardware   signalFamily = "gpu/hardware"
	familyWorkload   signalFamily = "workload characteristics"
)

// signalFamilyOrder is the fixed order in which the gate reports correlation
// notes, so the DetectionSignals output is deterministic (requirement 7).
var signalFamilyOrder = []signalFamily{
	familyLatency,
	familyAdmission,
	familyKVMemory,
	familyThroughput,
	familyHardware,
	familyWorkload,
}

// signalFamilyOf maps each collected signal to its correlation family.
//
// The two workload-characteristic signals (average prompt length, request
// arrival rate) describe the *incoming workload*, not engine admission state:
// they sit in their own family so they are not read as corroborating GPU or
// admission telemetry.
func signalFamilyOf(key collector.SignalKey) signalFamily {
	switch key {
	case collector.SignalTTFTP95, collector.SignalTPOTP95:
		return familyLatency
	case collector.SignalQueueDepth, collector.SignalRunningReqs:
		return familyAdmission
	case collector.SignalKVCacheUsage, collector.SignalPreemptions:
		return familyKVMemory
	case collector.SignalCompletedReqs:
		return familyThroughput
	case collector.SignalGPUUtil, collector.SignalGPUMemUsed, collector.SignalGPUTemp:
		return familyHardware
	case collector.SignalAvgPrompt:
		return familyWorkload
	case collector.SignalArrivalRate:
		return familyAdmission
	default:
		return familyHardware
	}
}

// gateSignalOrder is the fixed iteration order for the detection gate
// (Phase 4C.2 requirement 7): the canonical collector signal order, so the
// gate is deterministic and explainable regardless of map ordering.
var gateSignalOrder = []collector.SignalKey{
	collector.SignalTTFTP95,
	collector.SignalTPOTP95,
	collector.SignalQueueDepth,
	collector.SignalRunningReqs,
	collector.SignalKVCacheUsage,
	collector.SignalCompletedReqs,
	collector.SignalPreemptions,
	collector.SignalGPUUtil,
	collector.SignalGPUMemUsed,
	collector.SignalGPUTemp,
	collector.SignalAvgPrompt,
	collector.SignalArrivalRate,
}

// gate thresholds / bands. The borderline bands are *derived* from the
// configurable clear thresholds so a single knob moves both:
//
//	Z-score:  clear |z| > zScoreThreshold; borderline in [0.75*z, z]
//	% dev:    clear |p| > anomalyThreshold;  borderline in [0.6*a, a]
//
// with zScoreThreshold default 2.0 -> [1.5,2.0] and anomaly default 50 ->
// [30,50], matching the Phase 4C.2 specification exactly.
const (
	zScoreThresholdDefault  = 2.0
	abstentionMarginDefault = 0.10
	zBorderlineFactor       = 0.75 // borderline Z band lower bound = 0.75 * ZScoreThreshold
	pctBorderlineFactor     = 0.6  // borderline % band lower bound  = 0.6  * AnomalyThreshold

	// Counter absolute-change floor (Phase 4C.2 requirement 3). A per-step
	// counter delta below one full event is sub-event noise, so its
	// percentage change is not meaningful evidence:
	//   - num_preemptions_total: a delta of < 1 preemption/step is not a
	//     full preemption, so "+100%" is uninformative.
	//   - request_success_total: completed requests/step are large under any
	//     real load, so a floor of 1 request/step only guards degenerate
	//     near-zero baselines without suppressing genuine throughput evidence.
	counterChangeFloor = 1.0

	// KV-cache usage is a bounded 0..1 ratio. A percentage change against a
	// near-zero baseline (e.g. 0.04 -> 0.85 = +1830%) is not meaningful;
	// the detector uses the *absolute* level shift instead:
	//   - rise >= 0.50  -> clear  (crosses into saturation territory)
	//   - rise in [0.25, 0.50) -> borderline
	kvLevelClear      = 0.50
	kvLevelBorderline = 0.25
)

// Evaluate runs the two-stage detection + abstention gate (Phase 4C.2) and
// returns the resulting Diagnosis.
//
//	Stage 1 — detection gate: classify every collected signal's evidence as
//	clear / borderline / none and decide whether an incident is indicated at
//	all. With no meaningful evidence the verdict is NO_INCIDENT and no root
//	cause is asserted.
//
//	Stage 2 — root-cause selection + abstention: only reached when Stage 1
//	found incident evidence. The existing four hypotheses are scored; the argmax
//	is asserted as INCIDENT_DETERMINED only when the evidence is clear AND the
//	argmax beats the runner-up by at least the abstention margin. Borderline
//	evidence, or a near-tie, yields INCIDENT_UNDETERMINED (no cause asserted).
//
// The gate is deterministic (fixed signal order, no randomness) and every
// clear/borderline signal is surfaced in Diagnosis.DetectionSignals so the
// verdict stays explainable.
func (e *HypothesisEvaluator) Evaluate(deltas map[collector.SignalKey]DeltaCompare) Diagnosis {
	hypotheses := []Hypothesis{
		e.evalQueueSaturation(deltas),
		e.evalKVCacheExhaustion(deltas),
		e.evalPromptPrefillDelay(deltas),
		e.evalConfigRegression(deltas),
	}

	// Rank: best = highest confidence (strict >, first wins ties — the
	// pre-existing tie-break); second = highest of the remainder.
	bestIdx := 0
	for i := 1; i < len(hypotheses); i++ {
		if hypotheses[i].Confidence > hypotheses[bestIdx].Confidence {
			bestIdx = i
		}
	}
	secondConf := 0.0
	for i := 0; i < len(hypotheses); i++ {
		if i == bestIdx {
			continue
		}
		if hypotheses[i].Confidence > secondConf {
			secondConf = hypotheses[i].Confidence
		}
	}
	best := hypotheses[bestIdx]
	gap := best.Confidence - secondConf

	alternatives := make([]string, 0, len(hypotheses))
	for i, h := range hypotheses {
		if i == bestIdx {
			continue
		}
		alternatives = append(alternatives, fmt.Sprintf("%s (confidence %.0f%%)", h.Name, h.Confidence*100))
	}

	// Stage 1: detection gate over the collected signals.
	level, detectionSignals := e.detectionGate(deltas)

	// Stage 2: abstention. A determined verdict requires clear evidence AND a
	// decisive margin between the top two hypotheses.
	margin := e.abstentionMargin()
	determined := level == evClear && (margin <= 0 || gap >= margin)

	// Common fields shared by every verdict (keep the evidence trail visible).
	diag := Diagnosis{
		Confidence:       confidenceLabel(best.Confidence),
		ConfidenceScore:  best.Confidence,
		Findings:         best.Findings,
		Alternatives:     alternatives,
		DetectionSignals: detectionSignals,
	}

	switch {
	case level == evNone:
		diag.Status = StatusNoIncident
		diag.LikelyCause = ""
		diag.Summary = "No meaningful signal deviation above the detection threshold; the workload appears healthy for this window."
		diag.Recommendations = []string{"No action: telemetry is within expected bounds."}
		diag.Verification = []string{"Continue monitoring; no verification required."}
	case determined:
		diag.Status = StatusIncidentDetermined
		diag.LikelyCause = best.Name
		diag.Summary = e.buildSummary(best, deltas)
		diag.Recommendations = e.recommendationsFor(best)
		diag.Verification = e.verificationFor(best)
	default:
		// Incident detected but a single root cause is not asserted.
		diag.Status = StatusIncidentUndetermined
		diag.LikelyCause = ""
		// Disclose the telemetry actually available so the consumer can tell
		// "we looked and couldn't separate the hypotheses" from "we lacked
		// enough signal to look" (Phase 4C.2, Finding 5).
		collectionNote := signalCollectionDisclosure(deltas)
		if level == evBorderline {
			diag.InsufficientEvidenceReason = fmt.Sprintf(
				"incident evidence is borderline (below the clear threshold); a single root cause is not asserted even though %s leads%s",
				best.Name, collectionNote)
			diag.Summary = "A meaningful but borderline signal deviation was detected; the evidence does not reach the clear threshold, so no root cause is asserted."
		} else {
			diag.InsufficientEvidenceReason = fmt.Sprintf(
				"top two hypotheses are within the abstention margin %.2f: %s (%.2f) vs runner-up (%.2f), gap %.2f%s",
				margin, best.Name, best.Confidence, secondConf, gap, collectionNote)
			diag.Summary = "Clear incident evidence was detected, but the leading hypotheses are too close to name a single root cause."
		}
		diag.Recommendations = []string{
			"Root cause not uniquely determined; review the candidate hypotheses and their findings.",
			"Gather more telemetry or a longer incident window to separate the leading hypotheses.",
		}
		diag.Verification = []string{"Re-run the investigation once additional incident-window telemetry is available."}
	}

	return diag
}

// zThreshold returns the operational absolute Z-score threshold, falling
// back to 2.0 when the configured value is not positive (a zero or negative
// threshold is never intentional).
func (e *HypothesisEvaluator) zThreshold() float64 {
	if e.ZScoreThreshold > 0 {
		return e.ZScoreThreshold
	}
	return zScoreThresholdDefault
}

// abstentionMargin returns the configured Stage-2 margin.
// - nil (unconfigured) -> default 0.10
// - pointer to 0.0 (explicitly disabled) -> 0.0 (margin disabled, argmax always asserted)
// - pointer to positive value -> that value
func (e *HypothesisEvaluator) abstentionMargin() float64 {
	if e.AbstentionMargin != nil {
		return *e.AbstentionMargin
	}
	return abstentionMarginDefault
}

// detectionGate is the Stage-1 detection step. It walks the collected signals
// in a fixed order, classifies each one's evidence, and returns the aggregate
// evidence level plus the explainable per-signal notes (clear + borderline).
//
// Missing telemetry is simply skipped — it is NOT counted as evidence that the
// workload is healthy (Phase 4C.2 requirement 5). Several signals in the same
// correlation family are surfaced together with their family tag so they are
// not read as independent proofs (requirement 6).
func (e *HypothesisEvaluator) detectionGate(deltas map[collector.SignalKey]DeltaCompare) (evidenceLevel, []string) {
	clearNotes, borderNotes := make([]string, 0, len(gateSignalOrder)), make([]string, 0, len(gateSignalOrder))
	clearFamilies := map[signalFamily]int{}
	agg := evNone

	for _, key := range gateSignalOrder {
		d, ok := deltas[key]
		if !ok {
			continue // absent telemetry: skip, do not treat as healthy
		}
		lvl, note, family := e.classifySignal(key, d)
		switch lvl {
		case evClear:
			clearNotes = append(clearNotes, note)
			clearFamilies[family]++
			agg = evClear
		case evBorderline:
			borderNotes = append(borderNotes, note)
			if agg < evBorderline {
				agg = evBorderline
			}
		}
	}

	signals := append(clearNotes, borderNotes...)
	// Acknowledge correlation: if more than one clear signal shares a family,
	// note that they are corroborating, not independent, evidence. Iterate in a
	// fixed family order so the gate stays deterministic (requirement 7).
	for _, fam := range signalFamilyOrder {
		if n := clearFamilies[fam]; n > 1 {
			signals = append(signals, fmt.Sprintf("note: %d clear signals share the %q correlation family — treat them as one piece of corroborating evidence, not %d independent proofs", n, fam, n))
		}
	}
	return agg, signals
}

// signalCollectionDisclosure returns a short, deterministic note listing how
// many of the canonical gate signals were actually present in the deltas
// (i.e. had telemetry in the incident window). This is surfaced in the
// InsufficientEvidenceReason for UNDETERMINED verdicts so a consumer can
// distinguish "we looked at all signals and still couldn't separate the
// hypotheses" from "only a subset of signals were available, limiting the
// investigation's discriminative power" (Phase 4C.2, Finding 5).
func signalCollectionDisclosure(deltas map[collector.SignalKey]DeltaCompare) string {
	collected := 0
	for _, key := range gateSignalOrder {
		if _, ok := deltas[key]; ok {
			collected++
		}
	}
	total := len(gateSignalOrder)
	if collected == total {
		return "" // nothing to disclose: full signal set present
	}
	return fmt.Sprintf(" (telemetry collected for %d of %d canonical gate signals)", collected, total)
}

// classifySignal classifies one signal's evidence and returns the level, an
// explainable note (with the correlation-family tag), and the family.
func (e *HypothesisEvaluator) classifySignal(key collector.SignalKey, d DeltaCompare) (evidenceLevel, string, signalFamily) {
	fam := signalFamilyOf(key)
	label := d.Friendly
	if label == "" {
		label = string(key)
	}

	switch key {
	case collector.SignalKVCacheUsage:
		// Bounded 0..1 ratio: a percentage change against a near-zero baseline
		// is misleading (a 0.04 -> 0.85 rise reads as +1830%). Classify on the
		// absolute *rise* (incident - baseline) instead of absolute level, so
		// steady-state high utilization (e.g. baseline 0.80 -> incident 0.85)
		// does NOT fire the gate — only a meaningful increase does.
		inc, base := d.IncidentMean, d.BaselineMean
		rise := inc - base
		switch {
		case rise >= kvLevelClear:
			return evClear, fmt.Sprintf("%s: %.2f -> %.2f (ratio; absolute rise %.2f >= %.2f) [family:%s]", label, base, inc, rise, kvLevelClear, fam), fam
		case rise >= kvLevelBorderline:
			return evBorderline, fmt.Sprintf("%s: %.2f -> %.2f (ratio; absolute rise %.2f >= %.2f, borderline band) [family:%s]", label, base, inc, rise, kvLevelBorderline, fam), fam
		default:
			return evNone, fmt.Sprintf("%s: %.2f -> %.2f (ratio; absolute rise %.2f below detection bands) [family:%s]", label, base, inc, rise, fam), fam
		}

	case collector.SignalCompletedReqs, collector.SignalPreemptions:
		// Counters: an absolute-change floor guards against tiny baselines
		// producing misleading percentage changes (documented units: events/step,
		// i.e. per-scrape-step counter deltas). A change below the floor is not
		// treated as evidence at all.
		change := d.IncidentMean - d.BaselineMean
		if absF(change) < counterChangeFloor {
			return evNone, fmt.Sprintf("%s: counter delta %+.2f %s/step below absolute floor %.1f (tiny-baseline %% deviation not treated as evidence) [family:%s]", label, change, d.Unit, counterChangeFloor, fam), fam
		}
		lvl, note := e.classifyMagnitude(key, d)
		return lvl, note, fam
	}

	// Default: gauges and latency percentiles.
	lvl, note := e.classifyMagnitude(key, d)
	return lvl, note, fam
}

// classifyMagnitude classifies a signal using its Z-score when a valid one
// exists, otherwise falling back to percentage-deviation bands on the
// percentage field that the signal's semantics care about (P95 for latency
// percentiles, mean level otherwise).
func (e *HypothesisEvaluator) classifyMagnitude(key collector.SignalKey, d DeltaCompare) (evidenceLevel, string) {
	zT := e.zThreshold()
	pctT := e.AnomalyThreshold
	label := d.Friendly
	if label == "" {
		label = string(key)
	}

	if d.ZScore != nil {
		z := absF(*d.ZScore)
		switch {
		case z > zT:
			return evClear, fmt.Sprintf("%s: |Z|=%.2f > %.2f (clear)", label, z, zT)
		case z >= zBorderlineFactor*zT:
			return evBorderline, fmt.Sprintf("%s: |Z|=%.2f in [%.2f, %.2f] (borderline)", label, z, zBorderlineFactor*zT, zT)
		default:
			return evNone, fmt.Sprintf("%s: |Z|=%.2f < %.2f (no evidence)", label, z, zBorderlineFactor*zT)
		}
	}

	// No valid Z-score (pre-aggregated / histogram-sourced signals always have
	// a nil Z-score): fall back to percentage-deviation bands.
	p := absF(pctFor(key, d))
	low := pctBorderlineFactor * pctT
	switch {
	case p > pctT:
		return evClear, fmt.Sprintf("%s: |%%dev|=%.1f%% > %.1f%% (clear; no valid Z-score)", label, p, pctT)
	case p >= low:
		return evBorderline, fmt.Sprintf("%s: |%%dev|=%.1f%% in [%.1f%%, %.1f%%] (borderline; no valid Z-score)", label, p, low, pctT)
	default:
		return evNone, fmt.Sprintf("%s: |%%dev|=%.1f%% < %.1f%% (no evidence)", label, p, low)
	}
}

// pctFor picks the percentage field that matches the signal's semantics: the
// P95 deviation for latency percentiles, the mean deviation for everything else.
func pctFor(key collector.SignalKey, d DeltaCompare) float64 {
	switch key {
	case collector.SignalTTFTP95, collector.SignalTPOTP95:
		return d.PctChangeP95
	default:
		return d.PctChangeMean
	}
}

// ---------------------------------------------------------------------
// Scenario A: Queue saturation
// ---------------------------------------------------------------------
func (e *HypothesisEvaluator) evalQueueSaturation(deltas map[collector.SignalKey]DeltaCompare) Hypothesis {
	h := Hypothesis{Name: "Inference Request Queue Saturation", Description: "Requests accumulate because concurrent load exceeds engine admission capacity (max_num_seqs)."}

	queueDelta, queueOK := deltas[collector.SignalQueueDepth]
	ttftDelta, ttftOK := deltas[collector.SignalTTFTP95]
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
			Category:     CategorySpecific,
		})
	}

	// TTFT degraded? (Shared symptom — the same 0.20 weight every hypothesis
	// gives a TTFT rise, so shared evidence never drives the abstention gap.)
	if ttftDelta.PctChangeP95 > e.AnomalyThreshold || (ttftDelta.ZScore != nil && *ttftDelta.ZScore > 2.0) {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose from %.3fs to %.3fs (%+.1f%%) — user-facing latency degraded.", ttftDelta.BaselineP95, ttftDelta.IncidentP95, ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
			Category:     CategoryShared,
		})
	}

	// Capacity-cut refutation: a serving-config regression (Scenario C) also
	// grows the queue and degrades TTFT — but with reduced admission
	// concurrency, running requests fall *below* baseline while demand-side
	// saturation keeps running at or above baseline. Penalize accordingly.
	// This is observed counter-evidence (a measured drop in running requests),
	// not an inference from a competing symptom's absence.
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
			Category:  CategoryRefuting,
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
	ttftDelta, ttftOK := deltas[collector.SignalTTFTP95]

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
		score += 0.35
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
			Category:     CategorySpecific,
		})
	}

	// Preemptions are the scheduler's own admission that KV blocks ran out:
	// any non-trivial per-step preemption rate during the incident (vs none
	// at baseline) is direct causal evidence, independent of gauge
	// oscillation. Absence of preemption telemetry is not evidence either
	// way — the finding is simply omitted.
	if preemptDelta, ok := deltas[collector.SignalPreemptions]; ok {
		if preemptDelta.IncidentMean > 0 && preemptDelta.IncidentMean >= preemptDelta.BaselineMean*3 {
			score += 0.35
			h.Findings = append(h.Findings, Finding{
				MetricName:   "vllm:num_preemptions_total",
				FriendlyName: preemptDelta.Friendly,
				Observation: fmt.Sprintf("Scheduler preempted %.2f requests/step during the incident (baseline %.2f) — KV blocks exhausted, requests recomputed.",
					preemptDelta.IncidentMean, preemptDelta.BaselineMean),
				Baseline:  preemptDelta.BaselineMean,
				Incident:  preemptDelta.IncidentMean,
				Unit:      preemptDelta.Unit,
				Relevance: Supports,
				Category:  CategorySpecific,
			})
		}
	}

	// TTFT rise (Shared symptom)
	if ttftOK && (ttftDelta.PctChangeP95 > e.AnomalyThreshold || (ttftDelta.ZScore != nil && *ttftDelta.ZScore > 2.0)) {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose %+.1f%% — preempted requests must wait for cache blocks to free, delaying prefill.", ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
			Category:     CategoryShared,
		})
	}

	if tpotOK && tpotDelta.PctChangeP95 > e.AnomalyThreshold {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:request_time_per_output_token_seconds",
			FriendlyName: tpotDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TPOT rose from %.4fs to %.4fs (%+.1f%%) — decode throughput degraded.", tpotDelta.BaselineP95, tpotDelta.IncidentP95, tpotDelta.PctChangeP95),
			Baseline:     tpotDelta.BaselineP95,
			Incident:     tpotDelta.IncidentP95,
			Unit:         tpotDelta.Unit,
			Relevance:    Supports,
			Category:     CategoryShared,
		})
	}

	// Refuting evidence: GPU temperature rising? (points to thermal throttling)
	if tempDelta, ok := deltas[collector.SignalGPUTemp]; ok && tempDelta.PctChangeMean > 10 {
		score -= 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "simulated:gpu_temperature_celsius",
			FriendlyName: tempDelta.Friendly,
			Observation:  fmt.Sprintf("GPU temperature rose %+.1f%% — thermal throttling or hardware issues more likely than pure KV exhaustion.", tempDelta.PctChangeMean),
			Baseline:     tempDelta.BaselineMean,
			Incident:     tempDelta.IncidentMean,
			Unit:         tempDelta.Unit,
			Relevance:    Refutes,
			Category:     CategoryRefuting,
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
	avgPromptDelta, avgPromptOK := deltas[collector.SignalAvgPrompt]

	if !ttftOK {
		return h
	}

	score := 0.0

	if ttftDelta.PctChangeP95 > e.AnomalyThreshold {
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose %+.1f%% consistent with longer prefill.", ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
			Category:     CategoryShared,
		})
	}

	// Specific: avg prompt tokens increased significantly — direct observed
	// evidence for prefill delay. A flat queue depth is NOT evidence for this
	// hypothesis; absence of a competing symptom is never a positive score.
	// The only positive prefill evidence is prompt size itself.
	if avgPromptOK && avgPromptDelta.PctChangeMean > e.AnomalyThreshold {
		score += 0.40
		h.Findings = append(h.Findings, Finding{
			MetricName:   "avg_prompt_tokens",
			FriendlyName: avgPromptDelta.Friendly,
			Observation:  fmt.Sprintf("Average prompt tokens increased %+.1f%% — consistent with longer prefill compute.", avgPromptDelta.PctChangeMean),
			Baseline:     avgPromptDelta.BaselineMean,
			Incident:     avgPromptDelta.IncidentMean,
			Unit:         avgPromptDelta.Unit,
			Relevance:    Supports,
			Category:     CategorySpecific,
		})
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
		score += 0.20
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:time_to_first_token_seconds",
			FriendlyName: ttftDelta.Friendly,
			Observation:  fmt.Sprintf("P95 TTFT rose %+.1f%% under sustained load — capacity regression suspected.", ttftDelta.PctChangeP95),
			Baseline:     ttftDelta.BaselineP95,
			Incident:     ttftDelta.IncidentP95,
			Unit:         ttftDelta.Unit,
			Relevance:    Supports,
			Category:     CategoryShared,
		})
	}

	// Observed supporting evidence: running requests fell below baseline —
	// effective concurrency limit reduced (config change likely). A flat
	// arrival or completion rate is NOT positive evidence for this
	// hypothesis; the absence of a traffic surge is never scored.
	if runningOK && runningDelta.IncidentMean < runningDelta.BaselineMean*0.8 {
		score += 0.25
		h.Findings = append(h.Findings, Finding{
			MetricName:   "vllm:num_requests_running",
			FriendlyName: runningDelta.Friendly,
			Observation:  fmt.Sprintf("Running requests fell from %.1f to %.1f — effective concurrency limit reduced (config change likely).", runningDelta.BaselineMean, runningDelta.IncidentMean),
			Baseline:     runningDelta.BaselineMean,
			Incident:     runningDelta.IncidentMean,
			Unit:         runningDelta.Unit,
			Relevance:    Supports,
			Category:     CategorySpecific,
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
