// Package eval provides the simulation-based evaluation framework for
// measuring Fathom's diagnostic reliability.
//
// All evaluation results are SIMULATION-BASED and clearly labeled as such.
// This framework does not validate against real GPU hardware or live vLLM.
package eval

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/grafene/fathom/internal/engine"
)

// FaultType represents the type of injected fault.
type FaultType string

const (
	FaultQueueSpike       FaultType = "queue_spike"
	FaultKVExhaustion     FaultType = "kv_exhaustion"
	FaultConfigRegression FaultType = "config_regression"
	FaultPromptBurst      FaultType = "prompt_burst"
	FaultHealthy          FaultType = "healthy"
	FaultHoldoutCombined  FaultType = "combined_kv_queue"
	FaultHoldoutPartial   FaultType = "partial_kv_preemption"
)

// ExpectedDiagnosis maps fault types to the expected likely_cause string
// when Status is INCIDENT_DETERMINED. For FaultHealthy the engine does not
// assert a cause; the expected classification is the STATUS
// (NO_INCIDENT or INCIDENT_UNDETERMINED, which is a correct abstention),
// not a likely_cause string, so the healthy entry is empty.
var ExpectedDiagnosis = map[FaultType]string{
	FaultQueueSpike:       "Inference Request Queue Saturation",
	FaultKVExhaustion:     "KV Cache Exhaustion & Request Preemption",
	FaultConfigRegression: "Serving Configuration Regression",
	FaultPromptBurst:      "Large Prompt Prefill Delay",
	FaultHealthy:          "",                                         // Status-based; no expected cause string
	FaultHoldoutCombined:  "KV Cache Exhaustion & Request Preemption", // Primary expected
	FaultHoldoutPartial:   "KV Cache Exhaustion & Request Preemption",
}

// TrialResult records the outcome of a single evaluation trial.
type TrialResult struct {
	TrialID     int       `json:"trial_id"`
	FaultType   FaultType `json:"fault_type"`
	Seed        int64     `json:"seed"`
	InjectedAt  time.Time `json:"injected_at"`
	DiagnosedAt time.Time `json:"diagnosed_at"`
	// DetectionDelay is the end-to-end wall-clock time from fault injection
	// to completed investigation. It includes:
	// - Simulator fault manifestation wait (time for fault to affect metrics)
	// - Simulator tick effects
	// - Prometheus scrape/collection delay
	// - Investigation execution time
	// This is NOT pure engine execution latency.
	DetectionDelay time.Duration `json:"detection_delay_ms"`
	// Status is the engine's authoritative diagnosis classification
	// (NO_INCIDENT / INCIDENT_DETERMINED / INCIDENT_UNDETERMINED). All
	// metric classification keys off Status, not the LikelyCause string.
	Status       engine.DiagnosisStatus `json:"status"`
	LikelyCause  string                 `json:"likely_cause"` // Asserted cause only when Status == INCIDENT_DETERMINED
	Confidence   string                 `json:"confidence"`   // HIGH, MEDIUM, LOW
	Alternatives []string               `json:"alternatives"`
	CorrectTop1  bool                   `json:"correct_top1"`
	CorrectTop3  bool                   `json:"correct_top3"`
	Error        string                 `json:"error,omitempty"` // Non-empty if investigation failed
}

// ScenarioMetrics aggregates metrics across trials for one fault type.
type ScenarioMetrics struct {
	FaultType       FaultType `json:"fault_type"`
	Trials          int       `json:"trials"`           // Total attempted trials (including errors)
	CompletedTrials int       `json:"completed_trials"` // Successfully completed trials
	ErrorTrials     int       `json:"error_trials"`     // Trials with investigation errors
	CompletionRate  float64   `json:"completion_rate"`  // CompletedTrials / Trials
	// Binary Incident Detection (A)
	DetectedTP        int     `json:"detected_tp"` // Incident correctly detected
	DetectedFP        int     `json:"detected_fp"` // Incident reported during healthy
	DetectedTN        int     `json:"detected_tn"` // Healthy correctly identified
	DetectedFN        int     `json:"detected_fn"` // Injected incident not detected
	DetectedPrecision float64 `json:"detected_precision"`
	DetectedRecall    float64 `json:"detected_recall"`
	DetectedF1        float64 `json:"detected_f1"`
	// Multiclass Root-Cause Classification (B)
	ClassifiedTP        int     `json:"classified_tp"` // Correct root cause (Status == INCIDENT_DETERMINED, cause matches)
	ClassifiedFP        int     `json:"classified_fp"` // Incident detected but wrong/absent cause (DETERMINED wrong, or UNDETERMINED)
	ClassifiedFN        int     `json:"classified_fn"` // Missed root cause (NO_INCIDENT)
	ClassifiedPrecision float64 `json:"classified_precision"`
	ClassifiedRecall    float64 `json:"classified_recall"`
	ClassifiedF1        float64 `json:"classified_f1"`
	// Top-k accuracy among COMPLETED trials
	Top1Accuracy           float64 `json:"top1_accuracy"`            // Correct root cause / CompletedTrials
	Top3Accuracy           float64 `json:"top3_accuracy"`            // Correct in top-3 / CompletedTrials
	DeterminedTop1Accuracy float64 `json:"determined_top1_accuracy"` // Top-1 among INCIDENT_DETERMINED trials only (conditional)
	// Status breakdown among completed trials
	StatusCounts       map[string]int     `json:"status_counts"`       // e.g. {"NO_INCIDENT": n, "INCIDENT_DETERMINED": n, "INCIDENT_UNDETERMINED": n}
	HealthyAbstentions int                `json:"healthy_abstentions"` // Healthy trials with INCIDENT_UNDETERMINED (not FPs)
	FaultUndetermined  int                `json:"fault_undetermined"`  // Fault trials with INCIDENT_UNDETERMINED (detected but cause undetermined)
	MeanDelay          time.Duration      `json:"mean_detection_delay_ms"`
	MedianDelay        time.Duration      `json:"median_detection_delay_ms"`
	P95Delay           time.Duration      `json:"p95_detection_delay_ms"`
	ConfidenceDist     map[string]int     `json:"confidence_distribution"` // HIGH/MEDIUM/LOW counts
	Calibration        []CalibrationPoint `json:"calibration_curve"`       // reliability diagram points
}

// CalibrationPoint represents one bin in the reliability diagram.
type CalibrationPoint struct {
	ConfidenceTier string  `json:"confidence_tier"` // HIGH, MEDIUM, LOW
	PredictedProb  float64 `json:"predicted_probability"`
	EmpiricalAcc   float64 `json:"empirical_accuracy"`
	Count          int     `json:"count"`
}

// jsonTrialResult is the wire form of TrialResult. DetectionDelay is exposed
// as a floating-point millisecond value so JSON readers see consistent
// human-readable units instead of raw nanoseconds.
type jsonTrialResult struct {
	TrialID          int       `json:"trial_id"`
	FaultType        FaultType `json:"fault_type"`
	Seed             int64     `json:"seed"`
	InjectedAt       time.Time `json:"injected_at"`
	DiagnosedAt      time.Time `json:"diagnosed_at"`
	DetectionDelayMs float64   `json:"detection_delay_ms"`
	Status           string    `json:"status"`
	LikelyCause      string    `json:"likely_cause"`
	Confidence       string    `json:"confidence"`
	Alternatives     []string  `json:"alternatives"`
	CorrectTop1      bool      `json:"correct_top1"`
	CorrectTop3      bool      `json:"correct_top3"`
	Error            string    `json:"error,omitempty"`
}

// jsonScenarioMetrics is the wire form of ScenarioMetrics. The detection
// delay statistics are exposed as floating-point millisecond values.
type jsonScenarioMetrics struct {
	FaultType              FaultType          `json:"fault_type"`
	Trials                 int                `json:"trials"`
	CompletedTrials        int                `json:"completed_trials"`
	ErrorTrials            int                `json:"error_trials"`
	CompletionRate         float64            `json:"completion_rate"`
	DetectedTP             int                `json:"detected_tp"`
	DetectedFP             int                `json:"detected_fp"`
	DetectedTN             int                `json:"detected_tn"`
	DetectedFN             int                `json:"detected_fn"`
	DetectedPrecision      float64            `json:"detected_precision"`
	DetectedRecall         float64            `json:"detected_recall"`
	DetectedF1             float64            `json:"detected_f1"`
	ClassifiedTP           int                `json:"classified_tp"`
	ClassifiedFP           int                `json:"classified_fp"`
	ClassifiedFN           int                `json:"classified_fn"`
	ClassifiedPrecision    float64            `json:"classified_precision"`
	ClassifiedRecall       float64            `json:"classified_recall"`
	ClassifiedF1           float64            `json:"classified_f1"`
	Top1Accuracy           float64            `json:"top1_accuracy"`
	Top3Accuracy           float64            `json:"top3_accuracy"`
	DeterminedTop1Accuracy float64            `json:"determined_top1_accuracy"`
	StatusCounts           map[string]int     `json:"status_counts"`
	HealthyAbstentions     int                `json:"healthy_abstentions"`
	FaultUndetermined      int                `json:"fault_undetermined"`
	MeanDelayMs            float64            `json:"mean_detection_delay_ms"`
	MedianDelayMs          float64            `json:"median_detection_delay_ms"`
	P95DelayMs             float64            `json:"p95_detection_delay_ms"`
	ConfidenceDist         map[string]int     `json:"confidence_distribution"`
	Calibration            []CalibrationPoint `json:"calibration_curve"`
}

// MarshalJSON renders TrialResult with detection_delay_ms as a
// floating-point millisecond value.
func (t TrialResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(jsonTrialResult{
		TrialID:          t.TrialID,
		FaultType:        t.FaultType,
		Seed:             t.Seed,
		InjectedAt:       t.InjectedAt,
		DiagnosedAt:      t.DiagnosedAt,
		DetectionDelayMs: durationMs(t.DetectionDelay),
		Status:           string(t.Status),
		LikelyCause:      t.LikelyCause,
		Confidence:       t.Confidence,
		Alternatives:     t.Alternatives,
		CorrectTop1:      t.CorrectTop1,
		CorrectTop3:      t.CorrectTop3,
		Error:            t.Error,
	})
}

// UnmarshalJSON restores TrialResult from a floating-point millisecond
// value for detection_delay_ms.
func (t *TrialResult) UnmarshalJSON(data []byte) error {
	var j jsonTrialResult
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	*t = TrialResult{
		TrialID:        j.TrialID,
		FaultType:      j.FaultType,
		Seed:           j.Seed,
		InjectedAt:     j.InjectedAt,
		DiagnosedAt:    j.DiagnosedAt,
		DetectionDelay: time.Duration(j.DetectionDelayMs * 1e6),
		Status:         engine.DiagnosisStatus(j.Status),
		LikelyCause:    j.LikelyCause,
		Confidence:     j.Confidence,
		Alternatives:   j.Alternatives,
		CorrectTop1:    j.CorrectTop1,
		CorrectTop3:    j.CorrectTop3,
		Error:          j.Error,
	}
	return nil
}

// MarshalJSON renders ScenarioMetrics with the delay statistics as
// floating-point millisecond values.
func (m ScenarioMetrics) MarshalJSON() ([]byte, error) {
	return json.Marshal(jsonScenarioMetrics{
		FaultType:              m.FaultType,
		Trials:                 m.Trials,
		CompletedTrials:        m.CompletedTrials,
		ErrorTrials:            m.ErrorTrials,
		CompletionRate:         m.CompletionRate,
		DetectedTP:             m.DetectedTP,
		DetectedFP:             m.DetectedFP,
		DetectedTN:             m.DetectedTN,
		DetectedFN:             m.DetectedFN,
		DetectedPrecision:      m.DetectedPrecision,
		DetectedRecall:         m.DetectedRecall,
		DetectedF1:             m.DetectedF1,
		ClassifiedTP:           m.ClassifiedTP,
		ClassifiedFP:           m.ClassifiedFP,
		ClassifiedFN:           m.ClassifiedFN,
		ClassifiedPrecision:    m.ClassifiedPrecision,
		ClassifiedRecall:       m.ClassifiedRecall,
		ClassifiedF1:           m.ClassifiedF1,
		Top1Accuracy:           m.Top1Accuracy,
		Top3Accuracy:           m.Top3Accuracy,
		DeterminedTop1Accuracy: m.DeterminedTop1Accuracy,
		StatusCounts:           m.StatusCounts,
		HealthyAbstentions:     m.HealthyAbstentions,
		FaultUndetermined:      m.FaultUndetermined,
		MeanDelayMs:            durationMs(m.MeanDelay),
		MedianDelayMs:          durationMs(m.MedianDelay),
		P95DelayMs:             durationMs(m.P95Delay),
		ConfidenceDist:         m.ConfidenceDist,
		Calibration:            m.Calibration,
	})
}

// UnmarshalJSON restores ScenarioMetrics from floating-point millisecond
// values for the delay statistics.
func (m *ScenarioMetrics) UnmarshalJSON(data []byte) error {
	var j jsonScenarioMetrics
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	*m = ScenarioMetrics{
		FaultType:              j.FaultType,
		Trials:                 j.Trials,
		CompletedTrials:        j.CompletedTrials,
		ErrorTrials:            j.ErrorTrials,
		CompletionRate:         j.CompletionRate,
		DetectedTP:             j.DetectedTP,
		DetectedFP:             j.DetectedFP,
		DetectedTN:             j.DetectedTN,
		DetectedFN:             j.DetectedFN,
		DetectedPrecision:      j.DetectedPrecision,
		DetectedRecall:         j.DetectedRecall,
		DetectedF1:             j.DetectedF1,
		ClassifiedTP:           j.ClassifiedTP,
		ClassifiedFP:           j.ClassifiedFP,
		ClassifiedFN:           j.ClassifiedFN,
		ClassifiedPrecision:    j.ClassifiedPrecision,
		ClassifiedRecall:       j.ClassifiedRecall,
		ClassifiedF1:           j.ClassifiedF1,
		Top1Accuracy:           j.Top1Accuracy,
		Top3Accuracy:           j.Top3Accuracy,
		DeterminedTop1Accuracy: j.DeterminedTop1Accuracy,
		StatusCounts:           j.StatusCounts,
		HealthyAbstentions:     j.HealthyAbstentions,
		FaultUndetermined:      j.FaultUndetermined,
		MeanDelay:              time.Duration(j.MeanDelayMs * 1e6),
		MedianDelay:            time.Duration(j.MedianDelayMs * 1e6),
		P95Delay:               time.Duration(j.P95DelayMs * 1e6),
		ConfidenceDist:         j.ConfidenceDist,
		Calibration:            j.Calibration,
	}
	return nil
}

// EvaluationSummary is the complete evaluation output.
type EvaluationSummary struct {
	Timestamp        time.Time                     `json:"timestamp"`
	SimulatorVersion string                        `json:"simulator_version"`
	TotalTrials      int                           `json:"total_trials"`
	ScenarioMetrics  map[FaultType]ScenarioMetrics `json:"scenario_metrics"`
	OverallMetrics   OverallMetrics                `json:"overall_metrics"`
	ConfusionMatrix  ConfusionMatrix               `json:"confusion_matrix"`
}

// OverallMetrics aggregates across all fault types.
type OverallMetrics struct {
	// Binary incident detection metrics (A)
	MacroDetectedPrecision float64 `json:"macro_detected_precision"`
	MacroDetectedRecall    float64 `json:"macro_detected_recall"`
	MacroDetectedF1        float64 `json:"macro_detected_f1"`
	MicroDetectedPrecision float64 `json:"micro_detected_precision"`
	MicroDetectedRecall    float64 `json:"micro_detected_recall"`
	MicroDetectedF1        float64 `json:"micro_detected_f1"`

	// Multiclass root-cause classification metrics (B)
	MacroClassifiedPrecision float64 `json:"macro_classified_precision"`
	MacroClassifiedRecall    float64 `json:"macro_classified_recall"`
	MacroClassifiedF1        float64 `json:"macro_classified_f1"`
	MicroClassifiedPrecision float64 `json:"micro_classified_precision"`
	MicroClassifiedRecall    float64 `json:"micro_classified_recall"`
	MicroClassifiedF1        float64 `json:"micro_classified_f1"`

	// Top-k accuracy among completed trials
	OverallTop1 float64 `json:"overall_top1_accuracy"`
	OverallTop3 float64 `json:"overall_top3_accuracy"`

	// Healthy false positive rate (binary detection)
	FalsePositiveRate float64 `json:"false_positive_rate_healthy"`
}

// ConfusionMatrix holds per-scenario confusion matrices.
type ConfusionMatrix struct {
	Labels   []string              `json:"labels"`   // All possible diagnoses
	Matrices map[FaultType][][]int `json:"matrices"` // fault_type -> [actual][predicted]
}

// EvaluationConfig controls the evaluation run.
type EvaluationConfig struct {
	SimulatorURL        string
	PrometheusURL       string
	APIBaseURL          string // explicit Fathom API base URL; empty -> derive from PrometheusURL
	TrialsPerScenario   int
	OutputDir           string
	Scenarios           []FaultType
	HealthyTrials       int
	Seed                int64
	InvestigationWindow time.Duration
	BaselineWindow      time.Duration
	AnomalyThreshold    float64

	// AllowMissingFaultID enables legacy compatibility with simulator builds
	// that omit fault_id from the POST /faults/{type} response. By default
	// (false), an injection response without a fault_id FAILS the trial's
	// ground-truth assertion: without an echoed ID, the runner cannot verify
	// that the active fault is the one THIS trial injected (vs. a stale or
	// misattributed fault). Set to true only when evaluating against an
	// older simulator; then the check degrades to a type-only verification
	// with a warning log.
	AllowMissingFaultID bool
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() EvaluationConfig {
	return EvaluationConfig{
		SimulatorURL:        "http://localhost:8000",
		PrometheusURL:       "http://localhost:9090",
		TrialsPerScenario:   30,
		HealthyTrials:       30,
		OutputDir:           "eval_results",
		Seed:                time.Now().UnixNano(),
		InvestigationWindow: 2 * time.Minute,
		BaselineWindow:      2 * time.Minute,
		AnomalyThreshold:    50.0,
		Scenarios: []FaultType{
			FaultQueueSpike,
			FaultKVExhaustion,
			FaultConfigRegression,
			FaultPromptBurst,
			FaultHoldoutCombined,
			FaultHoldoutPartial,
		},
	}
}

// faultConfig maps fault type to injection parameters.
var faultConfig = map[FaultType]map[string]any{
	FaultQueueSpike: {
		"surge_requests":  40,
		"sustain_rps":     15.0,
		"sustain_seconds": 180,
	},
	FaultKVExhaustion: {
		"long_context_requests": 14,
		"sustain_rps":           0.5,
		"sustain_seconds":       180,
	},
	FaultConfigRegression: {},
	FaultPromptBurst: {
		"count": 8,
	},
	FaultHoldoutCombined: {
		"surge_requests":        20,
		"long_context_requests": 8,
		"sustain_rps":           10.0,
		"sustain_seconds":       180,
	},
	FaultHoldoutPartial: {
		"long_context_requests": 10,
		"sustain_rps":           0.3,
		"sustain_seconds":       180,
	},
}

// CalculateScenarioMetrics computes aggregate metrics from trial results.
//
// Produces two distinct measurement systems:
// A. Binary Incident Detection: incident vs no-incident
// B. Multiclass Root-Cause Classification: specific fault diagnosis
//
// Top-1/Top-3 accuracy is computed among COMPLETED trials only.
// Error trials are excluded from accuracy denominators but counted in Trials.
func CalculateScenarioMetrics(faultType FaultType, trials []TrialResult) ScenarioMetrics {
	var completedTrials int
	var errorTrials int
	var delays []time.Duration
	confDist := map[string]int{"HIGH": 0, "MEDIUM": 0, "LOW": 0}

	expected := ExpectedDiagnosis[faultType]

	// Binary incident detection counters
	var detectedTP, detectedFP, detectedTN, detectedFN int
	// Multiclass root-cause classification counters
	var classifiedTP, classifiedFP, classifiedFN int
	// Top-k accuracy among completed trials
	var correctTop1, correctTop3 int
	// Conditional Top-1 among INCIDENT_DETERMINED trials only
	var determinedTop1, determinedCount int
	// Status breakdown (all completed trials)
	statusCounts := map[string]int{
		string(engine.StatusNoIncident):           0,
		string(engine.StatusIncidentDetermined):   0,
		string(engine.StatusIncidentUndetermined): 0,
	}
	var healthyAbstentions, faultUndetermined int

	for _, t := range trials {
		if t.Error != "" {
			errorTrials++
			continue // Skip failed investigations for metrics
		}
		completedTrials++
		delays = append(delays, t.DetectionDelay)
		confDist[t.Confidence]++
		if _, ok := statusCounts[string(t.Status)]; !ok {
			statusCounts[string(t.Status)] = 0
		}
		statusCounts[string(t.Status)]++

		// === A. Binary Incident Detection (status-keyed) ===
		// "Detected" = Status is DETERMINED or UNDETERMINED (an incident was
		// signalled). NO_INCIDENT = not detected.
		detected := t.Status == engine.StatusIncidentDetermined ||
			t.Status == engine.StatusIncidentUndetermined
		if faultType == FaultHealthy {
			// 1. Healthy + NO_INCIDENT = correct negative (TN)
			// 2. Healthy + UNDETERMINED = healthy abstention (NOT a FP)
			// 3. Healthy + DETERMINED = false positive
			switch {
			case t.Status == engine.StatusIncidentDetermined:
				detectedFP++
			case t.Status == engine.StatusIncidentUndetermined:
				healthyAbstentions++
			default: // NO_INCIDENT (or unknown)
				detectedTN++
			}
		} else {
			// 4. Fault + NO_INCIDENT = false negative
			// 5. Fault + UNDETERMINED = detected incident, cause undetermined
			//    (binary TP; multiclass NOT a TP)
			// 6. Fault + DETERMINED = detected (binary TP); correct cause only
			//    when LikelyCause == expected
			switch {
			case t.Status == engine.StatusIncidentUndetermined:
				detectedTP++
				faultUndetermined++
			case detected: // DETERMINED
				detectedTP++
			default: // NO_INCIDENT (or unknown)
				detectedFN++
			}
		}

		// === B. Multiclass Root-Cause Classification (status-keyed) ===
		// Only applicable to fault scenarios (not healthy). A correct
		// diagnosis requires DETERMINED + matching cause; UNDETERMINED and
		// NO_INCIDENT are not correct root-cause calls.
		if faultType != FaultHealthy {
			determined := t.Status == engine.StatusIncidentDetermined
			isCorrect := determined && (t.LikelyCause == expected)
			isTop3 := isCorrect

			if determined {
				determinedCount++
				if isCorrect {
					determinedTop1++
				}
			}

			// Top-3 credit: correct cause reachable via alternatives.
			// Only meaningful when an incident was determined (a cause was
			// actually asserted); UNDETERMINED/NO_INCIDENT trials have no
			// asserted cause to rank.
			if determined {
				for _, alt := range t.Alternatives {
					if normalizeDiagnosis(alt) == expected {
						isTop3 = true
						break
					}
				}
			}

			switch {
			case isCorrect:
				classifiedTP++
				correctTop1++
			case determined:
				// Wrong root cause but an incident was determined
				classifiedFP++
			default:
				// NO_INCIDENT or UNDETERMINED: missed root cause
				classifiedFN++
			}

			if isTop3 {
				correctTop3++
			}
		}
	}

	// Binary incident detection metrics
	detectedPrecision := safeDiv(float64(detectedTP), float64(detectedTP+detectedFP))
	detectedRecall := safeDiv(float64(detectedTP), float64(detectedTP+detectedFN))
	detectedF1 := safeDiv(2*detectedPrecision*detectedRecall, detectedPrecision+detectedRecall)

	// Multiclass root-cause classification metrics
	classifiedPrecision := safeDiv(float64(classifiedTP), float64(classifiedTP+classifiedFP))
	classifiedRecall := safeDiv(float64(classifiedTP), float64(classifiedTP+classifiedFN))
	classifiedF1 := safeDiv(2*classifiedPrecision*classifiedRecall, classifiedPrecision+classifiedRecall)

	// Top-k accuracy among COMPLETED trials (not total attempted)
	top1Acc := safeDiv(float64(correctTop1), float64(completedTrials))
	top3Acc := safeDiv(float64(correctTop3), float64(completedTrials))
	// Conditional Top-1 among DETERMINED trials only
	condTop1 := safeDiv(float64(determinedTop1), float64(determinedCount))

	meanDelay, medianDelay, p95Delay := computeDelayStats(delays)

	// Calibration: bin by confidence tier
	calibration := computeCalibration(trials, faultType)

	completionRate := safeDiv(float64(completedTrials), float64(len(trials)))

	return ScenarioMetrics{
		FaultType:       faultType,
		Trials:          len(trials),
		CompletedTrials: completedTrials,
		ErrorTrials:     errorTrials,
		CompletionRate:  completionRate,
		// Binary incident detection
		DetectedTP:        detectedTP,
		DetectedFP:        detectedFP,
		DetectedTN:        detectedTN,
		DetectedFN:        detectedFN,
		DetectedPrecision: detectedPrecision,
		DetectedRecall:    detectedRecall,
		DetectedF1:        detectedF1,
		// Multiclass root-cause classification
		ClassifiedTP:        classifiedTP,
		ClassifiedFP:        classifiedFP,
		ClassifiedFN:        classifiedFN,
		ClassifiedPrecision: classifiedPrecision,
		ClassifiedRecall:    classifiedRecall,
		ClassifiedF1:        classifiedF1,
		// Top-k accuracy among completed trials
		Top1Accuracy:           top1Acc,
		Top3Accuracy:           top3Acc,
		DeterminedTop1Accuracy: condTop1,
		// Status breakdown
		StatusCounts:       statusCounts,
		HealthyAbstentions: healthyAbstentions,
		FaultUndetermined:  faultUndetermined,
		MeanDelay:          meanDelay,
		MedianDelay:        medianDelay,
		P95Delay:           p95Delay,
		ConfidenceDist:     confDist,
		Calibration:        calibration,
	}
}

// normalizeDiagnosis extracts the diagnosis name from strings like
// "Diagnosis Name (confidence XX%)" for exact matching.
func normalizeDiagnosis(s string) string {
	if idx := strings.Index(s, " (confidence"); idx > 0 {
		return s[:idx]
	}
	return s
}

func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func computeDelayStats(delays []time.Duration) (mean, median, p95 time.Duration) {
	if len(delays) == 0 {
		return 0, 0, 0
	}
	sorted := make([]time.Duration, len(delays))
	copy(sorted, delays)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	var sum time.Duration
	for _, d := range sorted {
		sum += d
	}
	mean = sum / time.Duration(len(sorted))
	median = sorted[len(sorted)/2]
	p95Idx := int(float64(len(sorted)) * 0.95)
	if p95Idx >= len(sorted) {
		p95Idx = len(sorted) - 1
	}
	p95 = sorted[p95Idx]
	return
}

func computeCalibration(trials []TrialResult, faultType FaultType) []CalibrationPoint {
	tiers := []string{"HIGH", "MEDIUM", "LOW"}
	expected := ExpectedDiagnosis[faultType]
	var points []CalibrationPoint

	for _, tier := range tiers {
		var correct, total int
		for _, t := range trials {
			if t.Confidence != tier || t.Error != "" {
				continue
			}
			total++
			var isCorrect bool
			if faultType == FaultHealthy {
				// A healthy trial is correct when no incident is reported
				// (NO_INCIDENT) or the engine abstains (UNDETERMINED).
				// DETERMINED = a false positive = incorrect.
				isCorrect = t.Status != engine.StatusIncidentDetermined
			} else {
				// Fault scenario: a correct diagnosis requires the incident to
				// be DETERMINED AND the asserted cause to match the expected
				// fault (or be reachable via the top alternatives).
				// UNDETERMINED/NO_INCIDENT trials never credit as correct.
				if t.Status == engine.StatusIncidentDetermined {
					isCorrect = (t.LikelyCause == expected)
					// Alternatives carry a " (confidence XX%)" suffix, so compare the
					// normalized diagnosis name exactly — a raw substring match would
					// credit a wrong cause that merely shares a fragment of the
					// expected string.
					for _, alt := range t.Alternatives {
						if normalizeDiagnosis(alt) == expected {
							isCorrect = true
							break
						}
					}
				}
			}
			if isCorrect {
				correct++
			}
		}
		if total > 0 {
			points = append(points, CalibrationPoint{
				ConfidenceTier: tier,
				PredictedProb:  confidenceToProb(tier),
				EmpiricalAcc:   float64(correct) / float64(total),
				Count:          total,
			})
		}
	}
	return points
}

func confidenceToProb(tier string) float64 {
	switch tier {
	case "HIGH":
		return 0.85
	case "MEDIUM":
		return 0.60
	case "LOW":
		return 0.25
	default:
		return 0.0
	}
}

// OverallMetricsFromScenarios computes overall metrics from scenario metrics.
//
// The aggregate false-positive rate is derived ONLY from the healthy
// scenario's counts; fault scenarios never contribute to its numerator or
// denominator. The denominator is the number of COMPLETED healthy trials
// (DetectedFP + DetectedTN + HealthyAbstentions), not ScenarioMetrics.Trials:
// errored healthy trials are excluded from detection counters, so using Trials
// as the denominator would silently understate the FP rate whenever a healthy
// trial failed (e.g. a ground-truth assertion error). Healthy abstentions
// (INCIDENT_UNDETERMINED on a healthy trial) are NOT false positives, but they
// ARE completed healthy trials in which the engine signalled something, so they
// belong in the denominator; they are excluded from the numerator.
func OverallMetricsFromScenarios(scenarios map[FaultType]ScenarioMetrics) OverallMetrics {
	var macroDetectedP, macroDetectedR, macroDetectedF1Sum float64
	var macroClassifiedP, macroClassifiedR, macroClassifiedF1Sum float64
	var microDetectedTP, microDetectedFP, microDetectedFN int
	var microClassifiedTP, microClassifiedFP, microClassifiedFN int
	var top1Sum, top3Sum float64
	var healthyDetectedFP, healthyDetectedTN, healthyAbstentions int
	count := 0

	for ft, m := range scenarios {
		if ft == FaultHealthy {
			healthyDetectedFP = m.DetectedFP
			healthyDetectedTN = m.DetectedTN
			healthyAbstentions = m.HealthyAbstentions
			continue
		}
		// Binary incident detection macro
		macroDetectedP += m.DetectedPrecision
		macroDetectedR += m.DetectedRecall
		macroDetectedF1Sum += m.DetectedF1
		microDetectedTP += m.DetectedTP
		microDetectedFP += m.DetectedFP
		microDetectedFN += m.DetectedFN
		// Multiclass root-cause classification macro
		macroClassifiedP += m.ClassifiedPrecision
		macroClassifiedR += m.ClassifiedRecall
		macroClassifiedF1Sum += m.ClassifiedF1
		microClassifiedTP += m.ClassifiedTP
		microClassifiedFP += m.ClassifiedFP
		microClassifiedFN += m.ClassifiedFN
		// Top-k accuracy
		top1Sum += m.Top1Accuracy
		top3Sum += m.Top3Accuracy
		count++
	}

	microDetectedP := safeDiv(float64(microDetectedTP), float64(microDetectedTP+microDetectedFP))
	microDetectedR := safeDiv(float64(microDetectedTP), float64(microDetectedTP+microDetectedFN))
	microDetectedF1 := safeDiv(2*microDetectedP*microDetectedR, microDetectedP+microDetectedR)

	microClassifiedP := safeDiv(float64(microClassifiedTP), float64(microClassifiedTP+microClassifiedFP))
	microClassifiedR := safeDiv(float64(microClassifiedTP), float64(microClassifiedTP+microClassifiedFN))
	microClassifiedF1 := safeDiv(2*microClassifiedP*microClassifiedR, microClassifiedP+microClassifiedR)

	return OverallMetrics{
		// Binary incident detection
		MacroDetectedPrecision: safeDiv(macroDetectedP, float64(count)),
		MacroDetectedRecall:    safeDiv(macroDetectedR, float64(count)),
		MacroDetectedF1:        safeDiv(macroDetectedF1Sum, float64(count)),
		MicroDetectedPrecision: microDetectedP,
		MicroDetectedRecall:    microDetectedR,
		MicroDetectedF1:        microDetectedF1,
		// Multiclass root-cause classification
		MacroClassifiedPrecision: safeDiv(macroClassifiedP, float64(count)),
		MacroClassifiedRecall:    safeDiv(macroClassifiedR, float64(count)),
		MacroClassifiedF1:        safeDiv(macroClassifiedF1Sum, float64(count)),
		MicroClassifiedPrecision: microClassifiedP,
		MicroClassifiedRecall:    microClassifiedR,
		MicroClassifiedF1:        microClassifiedF1,
		// Top-k accuracy
		OverallTop1: safeDiv(top1Sum, float64(count)),
		OverallTop3: safeDiv(top3Sum, float64(count)),
		// Healthy false positive rate = FP / completed healthy trials.
		// Denominator is DetectedFP + DetectedTN + HealthyAbstentions
		// (completed healthy trials), not Trials (which also counts errored
		// healthy trials). Abstentions (UNDETERMINED) stay in the denominator
		// but are not counted in the FP numerator.
		FalsePositiveRate: safeDiv(float64(healthyDetectedFP), float64(healthyDetectedFP+healthyDetectedTN+healthyAbstentions)),
	}
}

// BuildConfusionMatrix builds a per-scenario confusion matrix from trial
// results. For each fault type, the matrix's rows are that fault's expected
// diagnosis and the columns are the predicted diagnoses; cell [exp][pred]
// counts how often prediction `pred` was returned when `exp` was the true
// label.
//
// The label set is built up front from every observed prediction, every
// alternative, and every fault's expected diagnosis, so each fault's expected
// row is guaranteed to exist even when it was never the top-1 prediction.
func BuildConfusionMatrix(trialsByFault map[FaultType][]TrialResult) ConfusionMatrix {
	// The engine asserts no cause (empty LikelyCause) for both NO_INCIDENT and
	// INCIDENT_UNDETERMINED, and healthy faults have no expected cause string.
	// All of those collapse to a single "No Incident" display label in the
	// matrix so the rows/columns stay well-defined.
	confLabel := func(s string) string {
		if s == "" {
			return "No Incident"
		}
		return s
	}
	diagSet := map[string]bool{"No Incident": true}
	for ft, trials := range trialsByFault {
		if exp, ok := ExpectedDiagnosis[ft]; ok {
			diagSet[confLabel(exp)] = true
		}
		for _, t := range trials {
			if t.Error != "" {
				continue
			}
			diagSet[confLabel(t.LikelyCause)] = true
			for _, alt := range t.Alternatives {
				diagSet[confLabel(normalizeDiagnosis(alt))] = true
			}
		}
	}

	labels := make([]string, 0, len(diagSet))
	for l := range diagSet {
		labels = append(labels, l)
	}
	sort.Strings(labels)

	labelToIdx := make(map[string]int, len(labels))
	for i, l := range labels {
		labelToIdx[l] = i
	}

	matrices := make(map[FaultType][][]int, len(trialsByFault))
	for ft, trials := range trialsByFault {
		mat := make([][]int, len(labels))
		for i := range mat {
			mat[i] = make([]int, len(labels))
		}
		// The expected cause (or "" for healthy) is always in labels (collected
		// above via confLabel), so this index is guaranteed valid.
		expIdx := labelToIdx[confLabel(ExpectedDiagnosis[ft])]
		for _, t := range trials {
			if t.Error != "" {
				continue
			}
			// The predicted cause (or "" for NO_INCIDENT/UNDETERMINED) is
			// always in labels, so this index is guaranteed valid.
			predIdx := labelToIdx[confLabel(t.LikelyCause)]
			mat[expIdx][predIdx]++
		}
		matrices[ft] = mat
	}

	return ConfusionMatrix{
		Labels:   labels,
		Matrices: matrices,
	}
}

// WriteJSON writes the evaluation summary to a JSON file.
func WriteJSON(summary *EvaluationSummary, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(summary)
}

// WriteCSV writes trial-level results to a CSV file.
func WriteCSV(trials []TrialResult, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{"trial_id", "fault_type", "seed", "injected_at", "diagnosed_at",
		"detection_delay_ms", "status", "likely_cause", "confidence", "correct_top1", "correct_top3", "error"}
	if err := w.Write(header); err != nil {
		return err
	}

	for _, t := range trials {
		row := []string{
			fmt.Sprintf("%d", t.TrialID),
			string(t.FaultType),
			fmt.Sprintf("%d", t.Seed),
			t.InjectedAt.Format(time.RFC3339),
			t.DiagnosedAt.Format(time.RFC3339),
			fmt.Sprintf("%d", t.DetectionDelay.Milliseconds()),
			string(t.Status),
			t.LikelyCause,
			t.Confidence,
			fmt.Sprintf("%v", t.CorrectTop1),
			fmt.Sprintf("%v", t.CorrectTop3),
			t.Error,
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// WriteMarkdownReport writes a human-readable markdown report.
func WriteMarkdownReport(summary *EvaluationSummary, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	fmt.Fprintf(f, "# Fathom Diagnostic Reliability Evaluation Report\n\n")
	fmt.Fprintf(f, "**Generated:** %s  \n", summary.Timestamp.Format(time.RFC3339))
	fmt.Fprintf(f, "**Simulator Version:** %s  \n", summary.SimulatorVersion)
	fmt.Fprintf(f, "**Total Trials:** %d  \n\n", summary.TotalTrials)

	fmt.Fprintf(f, "> **DISCLAIMER:** All results are SIMULATION-BASED. This evaluation uses a synthetic inference simulator, not real GPU hardware or live vLLM runtime. Results do not validate real-world performance.\n\n")

	// Overall metrics
	fmt.Fprintf(f, "## Overall Metrics\n\n")
	fmt.Fprintf(f, "### A. Binary Incident Detection (Incident vs No-Incident)\n\n")
	fmt.Fprintf(f, "| Metric | Value |\n")
	fmt.Fprintf(f, "|--------|-------|\n")
	fmt.Fprintf(f, "| Macro Detected Precision | %.3f |\n", summary.OverallMetrics.MacroDetectedPrecision)
	fmt.Fprintf(f, "| Macro Detected Recall | %.3f |\n", summary.OverallMetrics.MacroDetectedRecall)
	fmt.Fprintf(f, "| Macro Detected F1 | %.3f |\n", summary.OverallMetrics.MacroDetectedF1)
	fmt.Fprintf(f, "| Micro Detected Precision | %.3f |\n", summary.OverallMetrics.MicroDetectedPrecision)
	fmt.Fprintf(f, "| Micro Detected Recall | %.3f |\n", summary.OverallMetrics.MicroDetectedRecall)
	fmt.Fprintf(f, "| Micro Detected F1 | %.3f |\n\n", summary.OverallMetrics.MicroDetectedF1)

	fmt.Fprintf(f, "### B. Multiclass Root-Cause Classification\n\n")
	fmt.Fprintf(f, "| Metric | Value |\n")
	fmt.Fprintf(f, "|--------|-------|\n")
	fmt.Fprintf(f, "| Macro Classified Precision | %.3f |\n", summary.OverallMetrics.MacroClassifiedPrecision)
	fmt.Fprintf(f, "| Macro Classified Recall | %.3f |\n", summary.OverallMetrics.MacroClassifiedRecall)
	fmt.Fprintf(f, "| Macro Classified F1 | %.3f |\n", summary.OverallMetrics.MacroClassifiedF1)
	fmt.Fprintf(f, "| Micro Classified Precision | %.3f |\n", summary.OverallMetrics.MicroClassifiedPrecision)
	fmt.Fprintf(f, "| Micro Classified Recall | %.3f |\n", summary.OverallMetrics.MicroClassifiedRecall)
	fmt.Fprintf(f, "| Micro Classified F1 | %.3f |\n\n", summary.OverallMetrics.MicroClassifiedF1)

	fmt.Fprintf(f, "### Top-K Accuracy (Among Completed Trials)\n\n")
	fmt.Fprintf(f, "| Metric | Value |\n")
	fmt.Fprintf(f, "|--------|-------|\n")
	fmt.Fprintf(f, "| Overall Top-1 Accuracy | %.3f |\n", summary.OverallMetrics.OverallTop1)
	fmt.Fprintf(f, "| Overall Top-3 Accuracy | %.3f |\n", summary.OverallMetrics.OverallTop3)
	fmt.Fprintf(f, "| False Positive Rate (Healthy) | %.3f |\n\n", summary.OverallMetrics.FalsePositiveRate)

	// Per-scenario metrics
	fmt.Fprintf(f, "## Per-Scenario Metrics\n\n")
	for ft, m := range summary.ScenarioMetrics {
		if m.Trials == 0 {
			continue
		}
		fmt.Fprintf(f, "### %s (%d trials, %d completed, %d errors, %.1f%% completion)\n\n",
			ft, m.Trials, m.CompletedTrials, m.ErrorTrials, m.CompletionRate*100)
		fmt.Fprintf(f, "#### A. Binary Incident Detection\n\n")
		fmt.Fprintf(f, "| Metric | Value |\n")
		fmt.Fprintf(f, "|--------|-------|\n")
		fmt.Fprintf(f, "| Detected TP | %d |\n", m.DetectedTP)
		fmt.Fprintf(f, "| Detected FP | %d |\n", m.DetectedFP)
		fmt.Fprintf(f, "| Detected TN | %d |\n", m.DetectedTN)
		fmt.Fprintf(f, "| Detected FN | %d |\n", m.DetectedFN)
		fmt.Fprintf(f, "| Detected Precision | %.3f |\n", m.DetectedPrecision)
		fmt.Fprintf(f, "| Detected Recall | %.3f |\n", m.DetectedRecall)
		fmt.Fprintf(f, "| Detected F1 | %.3f |\n\n", m.DetectedF1)

		if ft != FaultHealthy {
			fmt.Fprintf(f, "#### B. Multiclass Root-Cause Classification\n\n")
			fmt.Fprintf(f, "| Metric | Value |\n")
			fmt.Fprintf(f, "|--------|-------|\n")
			fmt.Fprintf(f, "| Classified TP | %d |\n", m.ClassifiedTP)
			fmt.Fprintf(f, "| Classified FP | %d |\n", m.ClassifiedFP)
			fmt.Fprintf(f, "| Classified FN | %d |\n", m.ClassifiedFN)
			fmt.Fprintf(f, "| Classified Precision | %.3f |\n", m.ClassifiedPrecision)
			fmt.Fprintf(f, "| Classified Recall | %.3f |\n", m.ClassifiedRecall)
			fmt.Fprintf(f, "| Classified F1 | %.3f |\n\n", m.ClassifiedF1)

			fmt.Fprintf(f, "#### Top-K Accuracy (Among Completed Trials)\n\n")
			fmt.Fprintf(f, "| Metric | Value |\n")
			fmt.Fprintf(f, "|--------|-------|\n")
			fmt.Fprintf(f, "| Top-1 Accuracy | %.3f |\n", m.Top1Accuracy)
			fmt.Fprintf(f, "| Top-3 Accuracy | %.3f |\n\n", m.Top3Accuracy)
		}

		fmt.Fprintf(f, "| Mean Detection Delay | %s |\n", m.MeanDelay)
		fmt.Fprintf(f, "| Median Detection Delay | %s |\n", m.MedianDelay)
		fmt.Fprintf(f, "| P95 Detection Delay | %s |\n", m.P95Delay)
		fmt.Fprintf(f, "| Confidence Distribution | HIGH: %d, MEDIUM: %d, LOW: %d |\n\n",
			m.ConfidenceDist["HIGH"], m.ConfidenceDist["MEDIUM"], m.ConfidenceDist["LOW"])

		// Calibration
		if len(m.Calibration) > 0 {
			fmt.Fprintf(f, "#### Confidence Calibration\n\n")
			fmt.Fprintf(f, "| Tier | Predicted Prob | Empirical Acc | Count |\n")
			fmt.Fprintf(f, "|------|----------------|---------------|-------|\n")
			for _, c := range m.Calibration {
				fmt.Fprintf(f, "| %s | %.2f | %.3f | %d |\n", c.ConfidenceTier, c.PredictedProb, c.EmpiricalAcc, c.Count)
			}
			fmt.Fprintf(f, "\n")
		}
	}

	// Confusion matrices
	fmt.Fprintf(f, "## Confusion Matrices\n\n")
	for ft, mat := range summary.ConfusionMatrix.Matrices {
		if ft == FaultHealthy {
			continue
		}
		fmt.Fprintf(f, "### %s\n\n", ft)
		fmt.Fprintf(f, "| Actual \\ Predicted |")
		for _, l := range summary.ConfusionMatrix.Labels {
			fmt.Fprintf(f, " %s |", truncate(l, 20))
		}
		fmt.Fprintf(f, "\n|")
		for range summary.ConfusionMatrix.Labels {
			fmt.Fprintf(f, "---|")
		}
		fmt.Fprintf(f, "\n")
		for i, row := range mat {
			fmt.Fprintf(f, "| %s |", truncate(summary.ConfusionMatrix.Labels[i], 20))
			for _, v := range row {
				fmt.Fprintf(f, " %d |", v)
			}
			fmt.Fprintf(f, "\n")
		}
		fmt.Fprintf(f, "\n")
	}

	// Healthy scenario FP analysis
	if m, ok := summary.ScenarioMetrics[FaultHealthy]; ok && m.Trials > 0 {
		fmt.Fprintf(f, "## Healthy Operation False Positive Analysis\n\n")
		fmt.Fprintf(f, "Trials: %d | Completed: %d | Errors: %d | Completion Rate: %.1f%%\n\n",
			m.Trials, m.CompletedTrials, m.ErrorTrials, m.CompletionRate*100)
		// The healthy FP rate is FP-count / completed healthy trials, matching
		// OverallMetrics.FalsePositiveRate. The denominator is DetectedFP +
		// DetectedTN + HealthyAbstentions (errored healthy trials are excluded
		// from detection counters, so Trials would understate the rate).
		// Abstentions (INCIDENT_UNDETERMINED) stay in the denominator but are
		// NOT counted as false positives. (DetectedPrecision for a healthy-only
		// scenario is 0/FP, not the FP rate.)
		fpRate := safeDiv(float64(m.DetectedFP), float64(m.DetectedFP+m.DetectedTN+m.HealthyAbstentions))
		fmt.Fprintf(f, "False Positives (incident determined): %d | Healthy Abstentions (undetermined): %d | Correct Negatives: %d\n",
			m.DetectedFP, m.HealthyAbstentions, m.DetectedTN)
		fmt.Fprintf(f, "FP Rate: %.3f\n\n", fpRate)
	}

	return nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}

// CPU and Memory benchmark result.
//
// InvestigationTime is kept as a time.Duration internally; on the wire it is
// exposed as a floating-point millisecond value (see MarshalJSON) rather than
// raw nanoseconds.
type ResourceBenchmark struct {
	Scenario           FaultType     `json:"scenario"`
	AvgWallClockMs     int64         `json:"avg_wall_clock_ms"`      // Wall-clock time per investigation (NOT CPU time)
	PeakGoRuntimeSysMB int64         `json:"peak_go_runtime_sys_mb"` // Peak Go runtime MemStats.Sys (virtual, NOT RSS)
	AvgGoRuntimeSysMB  int64         `json:"avg_go_runtime_sys_mb"`  // Average Go runtime MemStats.Sys (virtual, NOT RSS)
	InvestigationTime  time.Duration `json:"-"`                      // Wall-clock time (same as AvgWallClockMs); JSON-exposed as investigation_time_ms
}

// jsonResourceBenchmark is the wire form of ResourceBenchmark. Investigation
// time is expressed as a floating-point millisecond value so the JSON and CSV
// outputs read in consistent, human-readable units instead of raw nanoseconds.
type jsonResourceBenchmark struct {
	Scenario            FaultType `json:"scenario"`
	AvgWallClockMs      int64     `json:"avg_wall_clock_ms"`
	PeakGoRuntimeSysMB  int64     `json:"peak_go_runtime_sys_mb"`
	AvgGoRuntimeSysMB   int64     `json:"avg_go_runtime_sys_mb"`
	InvestigationTimeMs float64   `json:"investigation_time_ms"`
}

// durationMs converts a time.Duration to floating-point milliseconds.
func durationMs(d time.Duration) float64 {
	return float64(d.Nanoseconds()) / 1e6
}

// MarshalJSON renders ResourceBenchmark with investigation_time_ms as a
// floating-point millisecond value.
func (b ResourceBenchmark) MarshalJSON() ([]byte, error) {
	return json.Marshal(jsonResourceBenchmark{
		Scenario:            b.Scenario,
		AvgWallClockMs:      b.AvgWallClockMs,
		PeakGoRuntimeSysMB:  b.PeakGoRuntimeSysMB,
		AvgGoRuntimeSysMB:   b.AvgGoRuntimeSysMB,
		InvestigationTimeMs: durationMs(b.InvestigationTime),
	})
}

// UnmarshalJSON restores ResourceBenchmark from a floating-point millisecond
// value for investigation_time_ms.
func (b *ResourceBenchmark) UnmarshalJSON(data []byte) error {
	var j jsonResourceBenchmark
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	*b = ResourceBenchmark{
		Scenario:           j.Scenario,
		AvgWallClockMs:     j.AvgWallClockMs,
		PeakGoRuntimeSysMB: j.PeakGoRuntimeSysMB,
		AvgGoRuntimeSysMB:  j.AvgGoRuntimeSysMB,
		InvestigationTime:  time.Duration(j.InvestigationTimeMs * 1e6),
	}
	return nil
}

// WriteResourceBenchmarks writes resource benchmarks to CSV.
func WriteResourceBenchmarks(benchmarks []ResourceBenchmark, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{"scenario", "avg_wall_clock_ms", "peak_go_runtime_sys_mb", "avg_go_runtime_sys_mb", "investigation_time_ms"}
	if err := w.Write(header); err != nil {
		return err
	}

	for _, b := range benchmarks {
		row := []string{
			string(b.Scenario),
			fmt.Sprintf("%d", b.AvgWallClockMs),
			fmt.Sprintf("%d", b.PeakGoRuntimeSysMB),
			fmt.Sprintf("%d", b.AvgGoRuntimeSysMB),
			fmt.Sprintf("%.6f", durationMs(b.InvestigationTime)),
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}
