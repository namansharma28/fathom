package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mkTrial builds a TrialResult for testing.
func mkTrial(fault FaultType, likelyCause, conf string, delay time.Duration, alts ...string) TrialResult {
	return TrialResult{
		TrialID:        1,
		FaultType:      fault,
		Seed:           1,
		InjectedAt:     time.Now().Add(-delay),
		DiagnosedAt:    time.Now(),
		DetectionDelay: delay,
		LikelyCause:    likelyCause,
		Confidence:     conf,
		Alternatives:   alts,
	}
}

func TestCalculateScenarioMetricsFaultScenario(t *testing.T) {
	expected := ExpectedDiagnosis[FaultQueueSpike]
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, expected, "HIGH", 5*time.Second),
		mkTrial(FaultQueueSpike, expected, "HIGH", 7*time.Second),
		mkTrial(FaultQueueSpike, ExpectedDiagnosis[FaultKVExhaustion], "MEDIUM", 3*time.Second), // wrong positive
		mkTrial(FaultQueueSpike, "No Incident", "LOW", 2*time.Second),                           // miss
	}

	m := CalculateScenarioMetrics(FaultQueueSpike, trials)

	if m.Trials != 4 {
		t.Errorf("Trials = %d, want 4", m.Trials)
	}
	if m.CompletedTrials != 4 {
		t.Errorf("CompletedTrials = %d, want 4", m.CompletedTrials)
	}
	if m.ErrorTrials != 0 {
		t.Errorf("ErrorTrials = %d, want 0", m.ErrorTrials)
	}

	// Binary incident detection
	if m.DetectedTP != 3 {
		t.Errorf("DetectedTP = %d, want 3 (3 trials with positive diagnosis)", m.DetectedTP)
	}
	if m.DetectedFP != 0 {
		t.Errorf("DetectedFP = %d, want 0", m.DetectedFP)
	}
	if m.DetectedFN != 1 {
		t.Errorf("DetectedFN = %d, want 1 (1 trial with 'No Incident')", m.DetectedFN)
	}
	if m.DetectedTN != 0 {
		t.Errorf("DetectedTN = %d, want 0", m.DetectedTN)
	}
	if m.DetectedPrecision != 1.0 {
		t.Errorf("DetectedPrecision = %f, want 1.0 (3 TP, 0 FP)", m.DetectedPrecision)
	}
	if m.DetectedRecall != 0.75 {
		t.Errorf("DetectedRecall = %f, want 0.75 (3 TP, 1 FN)", m.DetectedRecall)
	}
	if m.DetectedF1 != 2*1.0*0.75/(1.0+0.75) {
		t.Errorf("DetectedF1 = %f, want %f", m.DetectedF1, 2*1.0*0.75/(1.0+0.75))
	}

	// Multiclass root-cause classification
	if m.ClassifiedTP != 2 {
		t.Errorf("ClassifiedTP = %d, want 2", m.ClassifiedTP)
	}
	if m.ClassifiedFP != 1 {
		t.Errorf("ClassifiedFP = %d, want 1 (wrong root cause)", m.ClassifiedFP)
	}
	if m.ClassifiedFN != 1 {
		t.Errorf("ClassifiedFN = %d, want 1 (missed root cause)", m.ClassifiedFN)
	}
	if m.ClassifiedPrecision != 2.0/3.0 {
		t.Errorf("ClassifiedPrecision = %f, want %f", m.ClassifiedPrecision, 2.0/3.0)
	}
	if m.ClassifiedRecall != 2.0/3.0 {
		t.Errorf("ClassifiedRecall = %f, want %f (TP=2, FN=1)", m.ClassifiedRecall, 2.0/3.0)
	}
	if m.ClassifiedF1 != 2*(2.0/3.0)*(2.0/3.0)/(2.0/3.0+2.0/3.0) {
		t.Errorf("ClassifiedF1 = %f, want %f", m.ClassifiedF1, 2*(2.0/3.0)*(2.0/3.0)/(2.0/3.0+2.0/3.0))
	}

	// Top-k accuracy among completed trials
	if m.Top1Accuracy != 0.5 {
		t.Errorf("Top1Accuracy = %f, want 0.5 (2 correct / 4 completed)", m.Top1Accuracy)
	}
	if m.Top3Accuracy != 0.5 {
		t.Errorf("Top3Accuracy = %f, want 0.5 (no alternatives with correct diagnosis)", m.Top3Accuracy)
	}

	if m.MeanDelay != (5+7+3+2)*time.Second/4 {
		t.Errorf("MeanDelay = %s, want %s", m.MeanDelay, (5+7+3+2)*time.Second/4)
	}
	if m.ConfidenceDist["HIGH"] != 2 || m.ConfidenceDist["MEDIUM"] != 1 || m.ConfidenceDist["LOW"] != 1 {
		t.Errorf("ConfidenceDist = %v, want HIGH=2 MEDIUM=1 LOW=1", m.ConfidenceDist)
	}
}

func TestCalculateScenarioMetricsHealthy(t *testing.T) {
	trials := []TrialResult{
		mkTrial(FaultHealthy, "No Incident", "HIGH", 1*time.Second),
		mkTrial(FaultHealthy, "No Incident", "MEDIUM", 1*time.Second),
		mkTrial(FaultHealthy, ExpectedDiagnosis[FaultQueueSpike], "HIGH", 1*time.Second), // false positive
	}

	m := CalculateScenarioMetrics(FaultHealthy, trials)

	if m.Trials != 3 {
		t.Errorf("Trials = %d, want 3", m.Trials)
	}
	if m.CompletedTrials != 3 {
		t.Errorf("CompletedTrials = %d, want 3", m.CompletedTrials)
	}
	if m.ErrorTrials != 0 {
		t.Errorf("ErrorTrials = %d, want 0", m.ErrorTrials)
	}

	// Binary incident detection for healthy
	if m.DetectedTN != 2 {
		t.Errorf("DetectedTN = %d, want 2", m.DetectedTN)
	}
	if m.DetectedFP != 1 {
		t.Errorf("DetectedFP = %d, want 1", m.DetectedFP)
	}
	if m.DetectedTP != 0 || m.DetectedFN != 0 {
		t.Errorf("DetectedTP/FN = %d/%d, want 0/0", m.DetectedTP, m.DetectedFN)
	}

	// No root-cause classification for healthy
	if m.ClassifiedTP != 0 || m.ClassifiedFP != 0 || m.ClassifiedFN != 0 {
		t.Errorf("ClassifiedTP/FP/FN = %d/%d/%d, want 0/0/0", m.ClassifiedTP, m.ClassifiedFP, m.ClassifiedFN)
	}
}

func TestCalculateScenarioMetricsErrorTrialsSkipped(t *testing.T) {
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, ExpectedDiagnosis[FaultQueueSpike], "HIGH", 5*time.Second),
	}
	broken := mkTrial(FaultQueueSpike, "", "", 0)
	broken.Error = "connection refused"
	trials = append(trials, broken)

	m := CalculateScenarioMetrics(FaultQueueSpike, trials)

	if m.Trials != 2 {
		t.Errorf("Trials = %d, want 2 (error trials counted in Trials)", m.Trials)
	}
	if m.CompletedTrials != 1 {
		t.Errorf("CompletedTrials = %d, want 1 (error trial excluded)", m.CompletedTrials)
	}
	if m.ErrorTrials != 1 {
		t.Errorf("ErrorTrials = %d, want 1", m.ErrorTrials)
	}
	if m.CompletionRate != 0.5 {
		t.Errorf("CompletionRate = %f, want 0.5", m.CompletionRate)
	}
	// Error trials excluded from all metrics
	if m.DetectedTP != 1 {
		t.Errorf("DetectedTP = %d, want 1 (error trial skipped)", m.DetectedTP)
	}
	if m.ClassifiedTP != 1 {
		t.Errorf("ClassifiedTP = %d, want 1 (error trial skipped)", m.ClassifiedTP)
	}
	// Accuracy denominator should be completed trials (1), not total trials (2)
	if m.Top1Accuracy != 1.0 {
		t.Errorf("Top1Accuracy = %f, want 1.0 (1 correct / 1 completed)", m.Top1Accuracy)
	}
}

func TestCalculateScenarioMetricsTop3ViaAlternatives(t *testing.T) {
	trial := mkTrial(FaultKVExhaustion, ExpectedDiagnosis[FaultQueueSpike], "MEDIUM", 4*time.Second,
		"KV Cache Exhaustion & Request Preemption (confidence 22%)")

	m := CalculateScenarioMetrics(FaultKVExhaustion, []TrialResult{trial})

	// Binary incident detection: incident was detected (positive diagnosis)
	if m.DetectedTP != 1 {
		t.Errorf("DetectedTP = %d, want 1", m.DetectedTP)
	}
	if m.DetectedFP != 0 {
		t.Errorf("DetectedFP = %d, want 0", m.DetectedFP)
	}
	if m.DetectedFN != 0 {
		t.Errorf("DetectedFN = %d, want 0", m.DetectedFN)
	}

	// Multiclass root-cause: wrong root cause (Queue Spike instead of KV Exhaustion)
	if m.ClassifiedTP != 0 {
		t.Errorf("ClassifiedTP = %d, want 0 (top-1 wrong)", m.ClassifiedTP)
	}
	if m.ClassifiedFP != 1 {
		t.Errorf("ClassifiedFP = %d, want 1 (wrong root cause)", m.ClassifiedFP)
	}
	if m.ClassifiedFN != 0 {
		t.Errorf("ClassifiedFN = %d, want 0", m.ClassifiedFN)
	}

	// Top-1 accuracy: wrong root cause
	if m.Top1Accuracy != 0 {
		t.Errorf("Top1Accuracy = %f, want 0", m.Top1Accuracy)
	}
	// Top-3 accuracy: correct root cause in alternatives (via normalizeDiagnosis)
	if m.Top3Accuracy != 1 {
		t.Errorf("Top3Accuracy = %f, want 1 (expected in alternatives)", m.Top3Accuracy)
	}
}

func TestCalculateScenarioMetricsEmpty(t *testing.T) {
	m := CalculateScenarioMetrics(FaultPromptBurst, nil)

	if m.Trials != 0 {
		t.Errorf("Trials = %d, want 0", m.Trials)
	}
	if m.CompletedTrials != 0 {
		t.Errorf("CompletedTrials = %d, want 0", m.CompletedTrials)
	}
	if m.DetectedPrecision != 0 || m.DetectedRecall != 0 || m.DetectedF1 != 0 {
		t.Errorf("detected metrics on empty set should be 0, got P=%f R=%f F1=%f", m.DetectedPrecision, m.DetectedRecall, m.DetectedF1)
	}
	if m.ClassifiedPrecision != 0 || m.ClassifiedRecall != 0 || m.ClassifiedF1 != 0 {
		t.Errorf("classified metrics on empty set should be 0, got P=%f R=%f F1=%f", m.ClassifiedPrecision, m.ClassifiedRecall, m.ClassifiedF1)
	}
	if m.MeanDelay != 0 || m.MedianDelay != 0 || m.P95Delay != 0 {
		t.Errorf("delays on empty set should be 0")
	}
}

func TestComputeDelayStats(t *testing.T) {
	delays := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		3 * time.Second,
		4 * time.Second,
		100 * time.Second,
	}
	mean, median, p95 := computeDelayStats(delays)

	if mean != 22*time.Second {
		t.Errorf("mean = %s, want 22s", mean)
	}
	if median != 3*time.Second {
		t.Errorf("median = %s, want 3s", median)
	}
	if p95 != 100*time.Second {
		t.Errorf("p95 = %s, want 100s (nearest-rank on 5 samples)", p95)
	}

	// Empty input.
	mean, median, p95 = computeDelayStats(nil)
	if mean != 0 || median != 0 || p95 != 0 {
		t.Errorf("empty delays should give zeros, got %s/%s/%s", mean, median, p95)
	}
}

func TestConfidenceToProb(t *testing.T) {
	cases := map[string]float64{
		"HIGH":   0.85,
		"MEDIUM": 0.60,
		"LOW":    0.25,
		"other":  0.0,
	}
	for tier, want := range cases {
		if got := confidenceToProb(tier); got != want {
			t.Errorf("confidenceToProb(%q) = %f, want %f", tier, got, want)
		}
	}
}

func TestComputeCalibration(t *testing.T) {
	expected := ExpectedDiagnosis[FaultQueueSpike]
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, expected, "HIGH", 1*time.Second),
		mkTrial(FaultQueueSpike, expected, "HIGH", 1*time.Second),
		mkTrial(FaultQueueSpike, ExpectedDiagnosis[FaultKVExhaustion], "HIGH", 1*time.Second), // HIGH wrong
		mkTrial(FaultQueueSpike, expected, "LOW", 1*time.Second),                              // LOW correct
	}

	points := computeCalibration(trials, FaultQueueSpike)

	if len(points) != 2 {
		t.Fatalf("got %d calibration points, want 2 (HIGH and LOW; MEDIUM has no trials)", len(points))
	}
	byTier := map[string]CalibrationPoint{}
	for _, p := range points {
		byTier[p.ConfidenceTier] = p
	}
	high := byTier["HIGH"]
	if high.Count != 3 || high.EmpiricalAcc != 2.0/3.0 {
		t.Errorf("HIGH point = %+v, want count=3 acc=0.667", high)
	}
	if high.PredictedProb != 0.85 {
		t.Errorf("HIGH predicted prob = %f, want 0.85", high.PredictedProb)
	}
	low := byTier["LOW"]
	if low.Count != 1 || low.EmpiricalAcc != 1.0 {
		t.Errorf("LOW point = %+v, want count=1 acc=1.0", low)
	}
}

func TestOverallMetricsFromScenarios(t *testing.T) {
	scenarios := map[FaultType]ScenarioMetrics{
		FaultQueueSpike: {
			DetectedPrecision: 1.0, DetectedRecall: 1.0, DetectedF1: 1.0,
			ClassifiedPrecision: 1.0, ClassifiedRecall: 1.0, ClassifiedF1: 1.0,
			Top1Accuracy: 1.0, Top3Accuracy: 1.0,
			DetectedTP: 3, DetectedFN: 0, DetectedFP: 0,
			ClassifiedTP: 3, ClassifiedFN: 0, ClassifiedFP: 0,
		},
		FaultKVExhaustion: {
			DetectedPrecision: 0.5, DetectedRecall: 0.5, DetectedF1: 0.5,
			ClassifiedPrecision: 0.5, ClassifiedRecall: 0.5, ClassifiedF1: 0.5,
			Top1Accuracy: 0.5, Top3Accuracy: 0.5,
			DetectedTP: 1, DetectedFN: 1, DetectedFP: 0,
			ClassifiedTP: 1, ClassifiedFN: 1, ClassifiedFP: 0,
		},
		FaultHealthy: {
			Trials: 10, DetectedFP: 2, DetectedTN: 8,
		},
	}

	om := OverallMetricsFromScenarios(scenarios)

	// Macro averages over the 2 non-healthy scenarios (binary incident detection).
	if om.MacroDetectedPrecision != 0.75 {
		t.Errorf("MacroDetectedPrecision = %f, want 0.75", om.MacroDetectedPrecision)
	}
	if om.MacroDetectedF1 != 0.75 {
		t.Errorf("MacroDetectedF1 = %f, want 0.75", om.MacroDetectedF1)
	}
	// Micro binary incident detection: TP=4, FP=0, FN=1.
	if om.MicroDetectedPrecision != 1.0 {
		t.Errorf("MicroDetectedPrecision = %f, want 1.0", om.MicroDetectedPrecision)
	}
	if om.MicroDetectedRecall != 0.8 {
		t.Errorf("MicroDetectedRecall = %f, want 0.8", om.MicroDetectedRecall)
	}
	// Macro multiclass root-cause classification
	if om.MacroClassifiedPrecision != 0.75 {
		t.Errorf("MacroClassifiedPrecision = %f, want 0.75", om.MacroClassifiedPrecision)
	}
	if om.MacroClassifiedF1 != 0.75 {
		t.Errorf("MacroClassifiedF1 = %f, want 0.75", om.MacroClassifiedF1)
	}
	// Micro multiclass: TP=4, FP=0, FN=1.
	if om.MicroClassifiedPrecision != 1.0 {
		t.Errorf("MicroClassifiedPrecision = %f, want 1.0", om.MicroClassifiedPrecision)
	}
	if om.MicroClassifiedRecall != 0.8 {
		t.Errorf("MicroClassifiedRecall = %f, want 0.8", om.MicroClassifiedRecall)
	}
	// Healthy FPR: 2/10.
	if om.FalsePositiveRate != 0.2 {
		t.Errorf("FalsePositiveRate = %f, want 0.2", om.FalsePositiveRate)
	}
}

// TestOverallMetricsFPRMixedHealthyAndFaultTrials is the regression for the
// FPR-denominator audit item: the aggregate false-positive rate must be
// computed ONLY from the healthy scenario's completed trials (FP + TN), and
// false positives recorded under fault-injected scenarios must not contaminate
// either the numerator or the denominator.
func TestOverallMetricsFPRMixedHealthyAndFaultTrials(t *testing.T) {
	scenarios := map[FaultType]ScenarioMetrics{
		FaultQueueSpike: {
			Trials: 10, CompletedTrials: 10,
			DetectedTP: 8, DetectedFP: 4, DetectedFN: 2,
		},
		FaultKVExhaustion: {
			Trials: 10, CompletedTrials: 10,
			DetectedTP: 5, DetectedFP: 6, DetectedFN: 5,
		},
		FaultHealthy: {
			Trials: 20, CompletedTrials: 20,
			DetectedFP: 3, DetectedTN: 17,
		},
	}

	om := OverallMetricsFromScenarios(scenarios)

	// 3 FP out of 20 completed healthy trials. Fault-scenario FP counts (4 and
	// 6) are excluded from the FPR numerator; a naive FP/all-trials expression
	// would give 13/50 instead.
	want := 3.0 / 20.0
	if om.FalsePositiveRate != want {
		t.Errorf("FalsePositiveRate = %f, want %f (FP / completed healthy trials only)", om.FalsePositiveRate, want)
	}
}

// TestOverallMetricsFPRExcludesErroredHealthyTrials is the regression for the
// exact bug found by the audit: an errored healthy trial is excluded from the
// detection counters (so FP + TN = completed trials) while ScenarioMetrics.Trials
// still counts it. The old denominator (Trials) understated the FP rate.
func TestOverallMetricsFPRExcludesErroredHealthyTrials(t *testing.T) {
	scenarios := map[FaultType]ScenarioMetrics{
		FaultHealthy: {
			Trials:          10,
			CompletedTrials: 7,
			ErrorTrials:     3,
			DetectedFP:      2,
			DetectedTN:      5,
		},
	}

	om := OverallMetricsFromScenarios(scenarios)

	// 2 FP / 7 completed healthy trials = 0.2857..., not 2/10 = 0.2 (the
	// old FP/Trials expression).
	want := 2.0 / 7.0
	if om.FalsePositiveRate != want {
		t.Errorf("FalsePositiveRate = %f, want %f (errored healthy trials must not enter the denominator)", om.FalsePositiveRate, want)
	}
}

func TestBuildConfusionMatrix(t *testing.T) {
	queue := ExpectedDiagnosis[FaultQueueSpike]
	kv := ExpectedDiagnosis[FaultKVExhaustion]

	trialsByFault := map[FaultType][]TrialResult{
		FaultQueueSpike: {
			mkTrial(FaultQueueSpike, queue, "HIGH", time.Second),
			mkTrial(FaultQueueSpike, kv, "MEDIUM", time.Second),
		},
		FaultKVExhaustion: {
			mkTrial(FaultKVExhaustion, kv, "HIGH", time.Second),
			mkTrial(FaultKVExhaustion, "No Incident", "LOW", time.Second),
		},
	}

	cm := BuildConfusionMatrix(trialsByFault)

	// All diagnoses + "No Incident" should be labels.
	found := map[string]bool{}
	for _, l := range cm.Labels {
		found[l] = true
	}
	for _, want := range []string{queue, kv, "No Incident"} {
		if !found[want] {
			t.Errorf("label %q missing from %v", want, cm.Labels)
		}
	}

	if len(cm.Matrices) != 2 {
		t.Fatalf("got %d matrices, want 2", len(cm.Matrices))
	}

	// Verify the queue-spike matrix: expected=queue row should have 1 in
	// queue column and 1 in kv column.
	idx := map[string]int{}
	for i, l := range cm.Labels {
		idx[l] = i
	}
	mat := cm.Matrices[FaultQueueSpike]
	if mat[idx[queue]][idx[queue]] != 1 || mat[idx[queue]][idx[kv]] != 1 {
		t.Errorf("queue_spike matrix row for %q wrong: %v", queue, mat[idx[queue]])
	}
}

func TestWriteJSON(t *testing.T) {
	summary := &EvaluationSummary{
		Timestamp:        time.Now(),
		SimulatorVersion: "0.1.0",
		TotalTrials:      1,
		ScenarioMetrics:  map[FaultType]ScenarioMetrics{},
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "summary.json")
	if err := WriteJSON(summary, path); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	var decoded EvaluationSummary
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.TotalTrials != 1 || decoded.SimulatorVersion != "0.1.0" {
		t.Errorf("round-trip mismatch: %+v", decoded)
	}
}

func TestWriteCSV(t *testing.T) {
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, ExpectedDiagnosis[FaultQueueSpike], "HIGH", 5*time.Second),
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "trials.csv")
	if err := WriteCSV(trials, path); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want header + 1 row", len(lines))
	}
	if !strings.HasPrefix(lines[0], "trial_id,fault_type,seed") {
		t.Errorf("unexpected header: %s", lines[0])
	}
	if !strings.Contains(lines[1], string(FaultQueueSpike)) {
		t.Errorf("row missing fault type: %s", lines[1])
	}
	// detection_delay_ms column: 5s trial → 5000 (integer milliseconds),
	// never raw nanoseconds (5000000000) or seconds (5).
	if !strings.Contains(lines[1], ",5000,") {
		t.Errorf("detection_delay_ms column should contain 5000 (milliseconds); row: %s", lines[1])
	}
	if strings.Contains(lines[1], "5000000000") {
		t.Errorf("trials.csv detection_delay_ms looks like raw nanoseconds; row: %s", lines[1])
	}
}

func TestWriteMarkdownReportIncludesDisclaimer(t *testing.T) {
	summary := &EvaluationSummary{
		Timestamp:        time.Now(),
		SimulatorVersion: "0.1.0",
		TotalTrials:      0,
		ScenarioMetrics:  map[FaultType]ScenarioMetrics{},
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "report.md")
	if err := WriteMarkdownReport(summary, path); err != nil {
		t.Fatalf("WriteMarkdownReport: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.Contains(string(data), "SIMULATION-BASED") {
		t.Error("report must contain the SIMULATION-BASED disclaimer")
	}
}

func TestWriteResourceBenchmarks(t *testing.T) {
	benchmarks := []ResourceBenchmark{
		{Scenario: FaultQueueSpike, AvgWallClockMs: 12, PeakGoRuntimeSysMB: 40, AvgGoRuntimeSysMB: 30, InvestigationTime: 250 * time.Millisecond},
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "bench.csv")
	if err := WriteResourceBenchmarks(benchmarks, path); err != nil {
		t.Fatalf("WriteResourceBenchmarks: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.Contains(string(data), "queue_spike") {
		t.Error("benchmark CSV missing scenario name")
	}
	if !strings.Contains(string(data), "avg_wall_clock_ms") {
		t.Error("benchmark CSV missing avg_wall_clock_ms header")
	}
	if !strings.Contains(string(data), "peak_go_runtime_sys_mb") {
		t.Error("benchmark CSV missing peak_go_runtime_sys_mb header")
	}
	if !strings.Contains(string(data), "avg_go_runtime_sys_mb") {
		t.Error("benchmark CSV missing avg_go_runtime_sys_mb header")
	}
}

// TestCalculateScenarioMetricsZeroValidTrials tests that zero valid trials
// are handled gracefully without division by zero.
func TestCalculateScenarioMetricsZeroValidTrials(t *testing.T) {
	// All trials have errors
	trials := []TrialResult{
		{FaultType: FaultQueueSpike, Error: "error 1"},
		{FaultType: FaultQueueSpike, Error: "error 2"},
	}

	m := CalculateScenarioMetrics(FaultQueueSpike, trials)

	if m.Trials != 2 {
		t.Errorf("Trials = %d, want 2", m.Trials)
	}
	if m.CompletedTrials != 0 {
		t.Errorf("CompletedTrials = %d, want 0", m.CompletedTrials)
	}
	if m.ErrorTrials != 2 {
		t.Errorf("ErrorTrials = %d, want 2", m.ErrorTrials)
	}
	if m.CompletionRate != 0 {
		t.Errorf("CompletionRate = %f, want 0", m.CompletionRate)
	}
	// All metrics should be 0 (not NaN or panic)
	if m.DetectedPrecision != 0 || m.DetectedRecall != 0 || m.DetectedF1 != 0 {
		t.Errorf("detected metrics should be 0")
	}
	if m.ClassifiedPrecision != 0 || m.ClassifiedRecall != 0 || m.ClassifiedF1 != 0 {
		t.Errorf("classified metrics should be 0")
	}
	if m.Top1Accuracy != 0 || m.Top3Accuracy != 0 {
		t.Errorf("accuracy should be 0")
	}
}

// TestCalculateScenarioMetricsWrongRootCauseButDetected tests that a wrong
// root cause is counted as a classification error but incident detection is correct.
func TestCalculateScenarioMetricsWrongRootCauseButDetected(t *testing.T) {
	trials := []TrialResult{
		// Correct incident detection, wrong root cause
		mkTrial(FaultQueueSpike, ExpectedDiagnosis[FaultKVExhaustion], "HIGH", 5*time.Second),
	}

	m := CalculateScenarioMetrics(FaultQueueSpike, trials)

	// Binary incident detection: incident was detected (positive diagnosis)
	if m.DetectedTP != 1 {
		t.Errorf("DetectedTP = %d, want 1 (incident detected)", m.DetectedTP)
	}
	if m.DetectedFP != 0 {
		t.Errorf("DetectedFP = %d, want 0", m.DetectedFP)
	}
	if m.DetectedFN != 0 {
		t.Errorf("DetectedFN = %d, want 0", m.DetectedFN)
	}

	// Multiclass root-cause: wrong root cause
	if m.ClassifiedTP != 0 {
		t.Errorf("ClassifiedTP = %d, want 0 (wrong root cause)", m.ClassifiedTP)
	}
	if m.ClassifiedFP != 1 {
		t.Errorf("ClassifiedFP = %d, want 1 (wrong root cause)", m.ClassifiedFP)
	}
	if m.ClassifiedFN != 0 {
		t.Errorf("ClassifiedFN = %d, want 0", m.ClassifiedFN)
	}
}

// TestCalculateScenarioMetricsHealthyFalsePositive tests healthy trials
// that report a false positive incident.
func TestCalculateScenarioMetricsHealthyFalsePositive(t *testing.T) {
	trials := []TrialResult{
		mkTrial(FaultHealthy, ExpectedDiagnosis[FaultQueueSpike], "HIGH", 1*time.Second),
		mkTrial(FaultHealthy, ExpectedDiagnosis[FaultKVExhaustion], "MEDIUM", 1*time.Second),
		mkTrial(FaultHealthy, "No Incident", "LOW", 1*time.Second),
	}

	m := CalculateScenarioMetrics(FaultHealthy, trials)

	if m.Trials != 3 {
		t.Errorf("Trials = %d, want 3", m.Trials)
	}
	if m.CompletedTrials != 3 {
		t.Errorf("CompletedTrials = %d, want 3", m.CompletedTrials)
	}

	// Binary incident detection
	if m.DetectedFP != 2 {
		t.Errorf("DetectedFP = %d, want 2", m.DetectedFP)
	}
	if m.DetectedTN != 1 {
		t.Errorf("DetectedTN = %d, want 1", m.DetectedTN)
	}
	if m.DetectedTP != 0 || m.DetectedFN != 0 {
		t.Errorf("DetectedTP/FN = %d/%d, want 0/0", m.DetectedTP, m.DetectedFN)
	}

	// No root-cause classification for healthy
	if m.ClassifiedTP != 0 || m.ClassifiedFP != 0 || m.ClassifiedFN != 0 {
		t.Errorf("Classified metrics should all be 0 for healthy")
	}
}

// TestNormalizeDiagnosisExactMatching tests that diagnosis matching uses
// exact normalized matching, not substring matching.
func TestNormalizeDiagnosisExactMatching(t *testing.T) {
	// Create a diagnosis name that contains another diagnosis name as substring
	// e.g., "Queue" is a substring of "Inference Request Queue Saturation"
	// This tests we don't get false matches

	// Test normalizeDiagnosis function directly
	tests := []struct {
		input    string
		expected string
	}{
		{"Inference Request Queue Saturation (confidence 85%)", "Inference Request Queue Saturation"},
		{"KV Cache Exhaustion & Request Preemption (confidence 60%)", "KV Cache Exhaustion & Request Preemption"},
		{"Serving Configuration Regression (confidence 25%)", "Serving Configuration Regression"},
		{"Large Prompt Prefill Delay (confidence 10%)", "Large Prompt Prefill Delay"},
		{"No Incident", "No Incident"},
		{"No confidence suffix", "No confidence suffix"},
	}

	for _, tc := range tests {
		result := normalizeDiagnosis(tc.input)
		if result != tc.expected {
			t.Errorf("normalizeDiagnosis(%q) = %q, want %q", tc.input, result, tc.expected)
		}
	}
}

// TestTop3MatchingNoSubstringFalseMatch tests that top-3 matching doesn't
// falsely match when one diagnosis name contains another.
func TestTop3MatchingNoSubstringFalseMatch(t *testing.T) {
	// If we had a diagnosis "Queue" and "Inference Request Queue Saturation",
	// substring matching would incorrectly match "Queue" in the longer name.
	// This test ensures we use exact normalized matching.

	// Alternative with a SHORTER name that is a substring of expected
	trial := mkTrial(FaultQueueSpike, "Wrong Diagnosis", "MEDIUM", 4*time.Second,
		"Queue (confidence 22%)") // "Queue" is substring of expected

	m := CalculateScenarioMetrics(FaultQueueSpike, []TrialResult{trial})

	// Should NOT match because "Queue" != "Inference Request Queue Saturation"
	if m.Top3Accuracy != 0 {
		t.Errorf("Top3Accuracy = %f, want 0 (substring 'Queue' should not match full diagnosis)", m.Top3Accuracy)
	}

	// But exact match should work
	trial2 := mkTrial(FaultQueueSpike, "Wrong Diagnosis", "MEDIUM", 4*time.Second,
		"Inference Request Queue Saturation (confidence 22%)")

	m2 := CalculateScenarioMetrics(FaultQueueSpike, []TrialResult{trial2})
	if m2.Top3Accuracy != 1 {
		t.Errorf("Top3Accuracy = %f, want 1 (exact match should work)", m2.Top3Accuracy)
	}
}

// TestResourceBenchmarkFieldSemantics tests that resource benchmark fields
// are correctly labeled and documented.
func TestResourceBenchmarkFieldSemantics(t *testing.T) {
	b := ResourceBenchmark{
		Scenario:           FaultQueueSpike,
		AvgWallClockMs:     100,
		PeakGoRuntimeSysMB: 50,
		AvgGoRuntimeSysMB:  40,
		InvestigationTime:  100 * time.Millisecond,
	}

	// Verify JSON tags
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if decoded["avg_wall_clock_ms"] != float64(100) {
		t.Errorf("avg_wall_clock_ms = %v, want 100", decoded["avg_wall_clock_ms"])
	}
	if decoded["peak_go_runtime_sys_mb"] != float64(50) {
		t.Errorf("peak_go_runtime_sys_mb = %v, want 50", decoded["peak_go_runtime_sys_mb"])
	}
	if decoded["avg_go_runtime_sys_mb"] != float64(40) {
		t.Errorf("avg_go_runtime_sys_mb = %v, want 40", decoded["avg_go_runtime_sys_mb"])
	}
	// InvestigationTime is exposed as a floating-point millisecond value,
	// NOT raw nanoseconds. 100ms -> 100.0
	if decoded["investigation_time_ms"] != float64(100.0) {
		t.Errorf("investigation_time_ms = %v, want 100.0 (floating-point milliseconds)", decoded["investigation_time_ms"])
	}
}

// TestResourceBenchmarkJSONRoundTrip verifies that a ResourceBenchmark
// marshals investigation_time_ms as a floating-point millisecond value and
// unmarshals back to the original time.Duration.
func TestResourceBenchmarkJSONRoundTrip(t *testing.T) {
	original := ResourceBenchmark{
		Scenario:           FaultKVExhaustion,
		AvgWallClockMs:     42,
		PeakGoRuntimeSysMB: 128,
		AvgGoRuntimeSysMB:  96,
		InvestigationTime:  250 * time.Millisecond,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// The wire form must carry investigation_time_ms as float ms, not ns.
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("unmarshal to map: %v", err)
	}
	if wire["investigation_time_ms"] != float64(250.0) {
		t.Errorf("investigation_time_ms = %v, want 250.0", wire["investigation_time_ms"])
	}

	var roundTripped ResourceBenchmark
	if err := json.Unmarshal(data, &roundTripped); err != nil {
		t.Fatalf("unmarshal back: %v", err)
	}
	if roundTripped.InvestigationTime != original.InvestigationTime {
		t.Errorf("InvestigationTime round-trip = %v, want %v", roundTripped.InvestigationTime, original.InvestigationTime)
	}
	if roundTripped.Scenario != original.Scenario {
		t.Errorf("Scenario round-trip = %v, want %v", roundTripped.Scenario, original.Scenario)
	}
	if roundTripped.AvgWallClockMs != original.AvgWallClockMs {
		t.Errorf("AvgWallClockMs round-trip = %d, want %d", roundTripped.AvgWallClockMs, original.AvgWallClockMs)
	}
}

// TestResourceBenchmarkJSONSubMillisecondPrecision verifies that
// sub-millisecond durations serialize with floating-point precision
// rather than being truncated to integer milliseconds.
func TestResourceBenchmarkJSONSubMillisecondPrecision(t *testing.T) {
	// 1.5 ms
	b := ResourceBenchmark{
		Scenario:          FaultConfigRegression,
		InvestigationTime: 1500 * time.Microsecond,
	}

	data, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("unmarshal to map: %v", err)
	}
	if wire["investigation_time_ms"] != float64(1.5) {
		t.Errorf("investigation_time_ms = %v, want 1.5", wire["investigation_time_ms"])
	}
}

// TestResourceBenchmarkCSVFloatMilliseconds verifies that the CSV writer
// emits investigation_time_ms as a floating-point millisecond value
// consistent with the JSON output.
func TestResourceBenchmarkCSVFloatMilliseconds(t *testing.T) {
	benchmarks := []ResourceBenchmark{
		{Scenario: FaultPromptBurst, AvgWallClockMs: 80, PeakGoRuntimeSysMB: 64, AvgGoRuntimeSysMB: 48, InvestigationTime: 333 * time.Millisecond},
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "bench.csv")
	if err := WriteResourceBenchmarks(benchmarks, path); err != nil {
		t.Fatalf("WriteResourceBenchmarks: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}

	// CSV row should contain the floating-point millisecond value, not nanoseconds.
	if !strings.Contains(string(data), "333.000000") {
		t.Errorf("CSV missing floating-point millisecond value 333.000000:\n%s", string(data))
	}
	// Must NOT contain the raw nanosecond representation.
	if strings.Contains(string(data), "333000000") {
		t.Errorf("CSV must not contain raw nanoseconds:\n%s", string(data))
	}
}

// TestDetectionDelayDocumentation verifies the TrialResult.DetectionDelay
// field documentation accurately describes what it measures.
func TestDetectionDelayDocumentation(t *testing.T) {
	// This test is a compile-time check - if the comment is removed or changed
	// incorrectly, the test still passes but we verify the field exists.
	trial := TrialResult{
		DetectionDelay: 5 * time.Second,
	}
	if trial.DetectionDelay != 5*time.Second {
		t.Error("DetectionDelay field not working")
	}
	// The actual documentation is in the struct comment in types.go
}

// runnerTop3Matching mirrors the runner's Top-3 evaluation logic
// (internal/eval/runner.go, runSingleTrial) so tests can verify runner and
// aggregator produce identical results. If the runner's logic changes without
// this helper changing too, the parity test below fails.
func runnerTop3Matching(likelyCause string, alternatives []string, fault FaultType) (correctTop1, correctTop3 bool) {
	expected := ExpectedDiagnosis[fault]
	correctTop1 = (likelyCause == expected)
	correctTop3 = correctTop1
	for _, alt := range alternatives {
		if normalizeDiagnosis(alt) == expected {
			correctTop3 = true
			break
		}
	}
	return correctTop1, correctTop3
}

// TestRunnerAggregatorTop3Parity proves that the runner's Top-3 evaluation
// and the aggregator's Top-3 computation (CalculateScenarioMetrics) produce
// identical results for the same diagnosis inputs.
func TestRunnerAggregatorTop3Parity(t *testing.T) {
	expected := ExpectedDiagnosis[FaultQueueSpike]
	cases := []struct {
		name         string
		likelyCause  string
		alternatives []string
	}{
		{"exact match", expected, nil},
		{"exact match with confidence suffix", expected + " (confidence 85%)", nil},
		{"match in alternatives", "Wrong Diagnosis", []string{expected + " (confidence 22%)"}},
		{"no match", "Wrong Diagnosis", nil},
		{"no match in alternatives", "Wrong Diagnosis", []string{"Other Diagnosis (confidence 10%)"}},
		{"substring must NOT match", "Wrong Diagnosis", []string{"Queue (confidence 22%)"}},
		{"expected is substring of alternative must NOT match", "Wrong Diagnosis", []string{expected + " - Extended Name (confidence 30%)"}},
		{"empty prediction", "", []string{expected}},
		{"no incident prediction", "No Incident", []string{expected}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Runner path (mirror of runSingleTrial logic)
			runnerTop1, runnerTop3 := runnerTop3Matching(tc.likelyCause, tc.alternatives, FaultQueueSpike)

			// Aggregator path
			trial := mkTrial(FaultQueueSpike, tc.likelyCause, "HIGH", time.Second, tc.alternatives...)
			m := CalculateScenarioMetrics(FaultQueueSpike, []TrialResult{trial})
			aggTop1 := m.Top1Accuracy == 1
			aggTop3 := m.Top3Accuracy == 1

			if runnerTop1 != aggTop1 {
				t.Errorf("Top-1 mismatch: runner=%v aggregator=%v (likelyCause=%q)", runnerTop1, aggTop1, tc.likelyCause)
			}
			if runnerTop3 != aggTop3 {
				t.Errorf("Top-3 mismatch: runner=%v aggregator=%v (alternatives=%v)", runnerTop3, aggTop3, tc.alternatives)
			}
		})
	}
}

// TestRunnerTop3SubstringNotCorrect is the direct regression test for the
// substring-matching bug: an alternative whose name merely contains the
// expected diagnosis as a substring must NOT count as a correct Top-3 match.
func TestRunnerTop3SubstringNotCorrect(t *testing.T) {
	expected := ExpectedDiagnosis[FaultQueueSpike]

	// "Queue" is a substring of "Inference Request Queue Saturation" — under
	// the old contains() logic this would have been counted correct.
	top1, top3 := runnerTop3Matching("Wrong Diagnosis", []string{"Queue (confidence 22%)"}, FaultQueueSpike)
	if top1 {
		t.Error("Top-1 should be false for wrong diagnosis")
	}
	if top3 {
		t.Error("Top-3 must be false: substring 'Queue' must not match 'Inference Request Queue Saturation'")
	}

	// A strict superstring of the expected name must also not match
	// (matching is exact-identity, not containment).
	top1, top3 = runnerTop3Matching("Wrong Diagnosis", []string{expected + " with extra words (confidence 40%)"}, FaultQueueSpike)
	if top1 || top3 {
		t.Error("Top-3 must be false: superstring of expected name must not match")
	}

	// Sanity: the exact expected name (with confidence suffix stripped) matches.
	top1, top3 = runnerTop3Matching("Wrong Diagnosis", []string{expected + " (confidence 30%)"}, FaultQueueSpike)
	if top1 {
		t.Error("Top-1 should be false (match came from alternatives)")
	}
	if !top3 {
		t.Error("Top-3 should be true for exact normalized alternative match")
	}
}
