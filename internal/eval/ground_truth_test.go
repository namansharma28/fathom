package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grafene/fathom/internal/engine"
)

// ---------------------------------------------------------------------------
// Item 1: delay fields marshal as milliseconds, not nanoseconds.
// ---------------------------------------------------------------------------

func TestTrialResultDelayMarshalsAsMilliseconds(t *testing.T) {
	tr := mkTrial(FaultQueueSpike, "", "X", "HIGH", 4500*time.Millisecond)

	data, err := json.Marshal(tr)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw struct {
		DetectionDelayMs float64 `json:"detection_delay_ms"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal into raw struct: %v", err)
	}
	if raw.DetectionDelayMs != 4500.0 {
		t.Errorf("detection_delay_ms = %v, want 4500 (raw nanoseconds would be 4.5e+09)", raw.DetectionDelayMs)
	}

	// Round-trip must preserve the internal Duration.
	var back TrialResult
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal into TrialResult: %v", err)
	}
	if back.DetectionDelay != 4500*time.Millisecond {
		t.Errorf("round-trip DetectionDelay = %v, want 4.5s", back.DetectionDelay)
	}
}

func TestScenarioMetricsDelaysMarshalAsMilliseconds(t *testing.T) {
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, "", "X", "HIGH", 5*time.Second),
		mkTrial(FaultQueueSpike, "", "X", "HIGH", 7*time.Second),
		mkTrial(FaultQueueSpike, "", "X", "HIGH", 3*time.Second),
	}
	m := CalculateScenarioMetrics(FaultQueueSpike, trials)

	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw struct {
		MeanMs   float64 `json:"mean_detection_delay_ms"`
		MedianMs float64 `json:"median_detection_delay_ms"`
		P95Ms    float64 `json:"p95_detection_delay_ms"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if raw.MeanMs != 5000.0 {
		t.Errorf("mean_detection_delay_ms = %v, want 5000", raw.MeanMs)
	}
	if raw.MedianMs != 5000.0 {
		t.Errorf("median_detection_delay_ms = %v, want 5000", raw.MedianMs)
	}
	if raw.P95Ms != 7000.0 {
		t.Errorf("p95_detection_delay_ms = %v, want 7000", raw.P95Ms)
	}

	// Round-trip preserves internal Duration semantics (existing test at
	// types_test.go asserts MeanDelay == (5+7+3)*time.Second/3 internally).
	var back ScenarioMetrics
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal into ScenarioMetrics: %v", err)
	}
	if back.MeanDelay != (5+7+3)*time.Second/3 {
		t.Errorf("round-trip MeanDelay = %v, want %v", back.MeanDelay, (5+7+3)*time.Second/3)
	}
}

// TestEvaluationSummaryAllMsFieldsMarshalAsMilliseconds is the combined
// audit test for the full summary document: every JSON field whose name
// ends in _ms — including the nested per-scenario delay statistics — must
// serialize as floating-point milliseconds, never raw nanoseconds or
// seconds.
func TestEvaluationSummaryAllMsFieldsMarshalAsMilliseconds(t *testing.T) {
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, "", "X", "HIGH", 5*time.Second),
	}
	summary := &EvaluationSummary{
		Timestamp:   time.Now(),
		TotalTrials: 1,
		ScenarioMetrics: map[FaultType]ScenarioMetrics{
			FaultQueueSpike: CalculateScenarioMetrics(FaultQueueSpike, trials),
		},
	}

	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	var raw struct {
		ScenarioMetrics map[string]struct {
			MeanMs   float64 `json:"mean_detection_delay_ms"`
			MedianMs float64 `json:"median_detection_delay_ms"`
			P95Ms    float64 `json:"p95_detection_delay_ms"`
		} `json:"scenario_metrics"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got, ok := raw.ScenarioMetrics[string(FaultQueueSpike)]
	if !ok {
		t.Fatalf("summary JSON missing scenario_metrics[%s]: %s", FaultQueueSpike, string(data))
	}
	// Single 5s trial: mean = median = p95 = 5000 ms. Raw nanoseconds would
	// be ~5e18; the pre-fix behavior emitted 5e9 (raw Duration int64).
	for name, val := range map[string]float64{
		"mean_detection_delay_ms":   got.MeanMs,
		"median_detection_delay_ms": got.MedianMs,
		"p95_detection_delay_ms":    got.P95Ms,
	} {
		if val != 5000.0 {
			t.Errorf("%s = %v, want 5000.0", name, val)
		}
	}
}

// ---------------------------------------------------------------------------
// Item 2: the Markdown report's healthy FP-rate line.
// ---------------------------------------------------------------------------

func TestMarkdownReportHealthyFPRate(t *testing.T) {
	// 10 healthy trials, 3 FPs → the report must print 0.300, not
	// DetectedPrecision (which for a healthy-only scenario is 0/FP = 0.000).
	trials := make([]TrialResult, 0, 10)
	for i := 0; i < 10; i++ {
		// Phase 4C.2: statuses drive classification — a healthy FP requires a
		// DETERMINED status; NO_INCIDENT is the correct negative.
		switch {
		case i < 3:
			trials = append(trials, mkTrial(FaultHealthy, engine.StatusIncidentDetermined, ExpectedDiagnosis[FaultQueueSpike], "HIGH", time.Second))
		default:
			trials = append(trials, mkTrial(FaultHealthy, engine.StatusNoIncident, "", "HIGH", time.Second))
		}
	}
	m := CalculateScenarioMetrics(FaultHealthy, trials)
	if m.DetectedFP != 3 {
		t.Fatalf("setup: DetectedFP = %d, want 3", m.DetectedFP)
	}
	summary := &EvaluationSummary{
		Timestamp:       time.Now(),
		TotalTrials:     10,
		ScenarioMetrics: map[FaultType]ScenarioMetrics{FaultHealthy: m},
	}

	outDir := t.TempDir()
	path := filepath.Join(outDir, "report.md")
	if err := WriteMarkdownReport(summary, path); err != nil {
		t.Fatalf("WriteMarkdownReport: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if !strings.Contains(string(content), "FP Rate: 0.300") {
		t.Errorf("report does not contain 'FP Rate: 0.300'; excerpt:\n%s", excerptLine(content, "FP Rate"))
	}
	if strings.Contains(string(content), "FP Rate: 0.000") {
		t.Errorf("report still prints FP Rate 0.000 (DetectedPrecision leak)")
	}
}

// TestMarkdownReportFPRExcludesErroredHealthyTrials is the per-scenario
// counterpart of the aggregate FPR regression: errored healthy trials are
// excluded from detection counters, so the healthy-section FP rate must be
// FP / (FP + TN), never FP / Trials.
func TestMarkdownReportFPRExcludesErroredHealthyTrials(t *testing.T) {
	// 10 healthy trials: 3 FP, 4 TN, 3 errored.
	trials := make([]TrialResult, 0, 10)
	for i := 0; i < 10; i++ {
		switch {
		case i < 3:
			// Detected a fault that was not injected → FP (DETERMINED status).
			trials = append(trials, mkTrial(FaultHealthy, engine.StatusIncidentDetermined, ExpectedDiagnosis[FaultQueueSpike], "HIGH", time.Second))
		case i < 7:
			trials = append(trials, mkTrial(FaultHealthy, engine.StatusNoIncident, "", "HIGH", time.Second))
		default:
			tr := mkTrial(FaultHealthy, "", "", "HIGH", 0)
			tr.Error = "ground-truth assertion failed: simulated error"
			trials = append(trials, tr)
		}
	}
	m := CalculateScenarioMetrics(FaultHealthy, trials)
	if m.DetectedFP != 3 || m.DetectedTN != 4 || m.ErrorTrials != 3 {
		t.Fatalf("setup: FP=%d TN=%d Errors=%d, want 3/4/3", m.DetectedFP, m.DetectedTN, m.ErrorTrials)
	}
	summary := &EvaluationSummary{
		Timestamp:       time.Now(),
		TotalTrials:     10,
		ScenarioMetrics: map[FaultType]ScenarioMetrics{FaultHealthy: m},
	}

	outDir := t.TempDir()
	path := filepath.Join(outDir, "report.md")
	if err := WriteMarkdownReport(summary, path); err != nil {
		t.Fatalf("WriteMarkdownReport: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	// 3 / (3 + 4) = 0.429. The old FP/Trials expression would print 0.300.
	if !strings.Contains(string(content), "FP Rate: 0.429") {
		t.Errorf("report does not contain 'FP Rate: 0.429' (errored trials must be excluded); excerpt:\n%s", excerptLine(content, "FP Rate"))
	}
	if strings.Contains(string(content), "FP Rate: 0.300") {
		t.Errorf("report still uses Trials as the FPR denominator (FP Rate: 0.300)")
	}
}

// excerptLine returns the first line of content containing substr, for
// readable test failure output.
func excerptLine(content []byte, substr string) string {
	for _, line := range strings.Split(string(content), "\n") {
		if strings.Contains(line, substr) {
			return line
		}
	}
	return "<not found>"
}

// ---------------------------------------------------------------------------
// Item 3: computeCalibration uses exact normalized matching.
// ---------------------------------------------------------------------------

func TestCalibrationExactMatching(t *testing.T) {
	expected := ExpectedDiagnosis[FaultQueueSpike]
	// A wrong alternative that merely shares a fragment of the expected
	// string ("Request Queue Saturation (confidence 50%)") must NOT be
	// credited by the substring match the old code used.
	trials := []TrialResult{
		mkTrial(FaultQueueSpike, engine.StatusIncidentDetermined, "KV Cache Exhaustion & Request Preemption", "HIGH", time.Second,
			"Request Queue Saturation (confidence 50%)"),
		mkTrial(FaultQueueSpike, engine.StatusIncidentDetermined, expected, "HIGH", time.Second),
	}

	points := computeCalibration(trials, FaultQueueSpike)
	if len(points) == 0 {
		t.Fatal("no calibration points")
	}
	var high *CalibrationPoint
	for i := range points {
		if points[i].ConfidenceTier == "HIGH" {
			high = &points[i]
		}
	}
	if high == nil {
		t.Fatal("no HIGH calibration point")
	}
	if high.Count != 2 {
		t.Errorf("HIGH count = %d, want 2", high.Count)
	}
	if high.EmpiricalAcc != 0.5 {
		t.Errorf("HIGH EmpiricalAcc = %v, want 0.5 (exact matching credits only the true positive)", high.EmpiricalAcc)
	}
}

// ---------------------------------------------------------------------------
// Item 5: runner ground-truth assertions (stubbed simulator).
// ---------------------------------------------------------------------------

// stubSimulator is a minimal fake of the simulator's fault/eval endpoints so
// runner ground-truth behavior can be tested without the real simulator.
type stubSimulator struct {
	mu                 sync.Mutex
	activeID           string
	activeType         string
	resetNoop          bool   // when true, reset leaves the fault active
	injectNoop         bool   // when true, injection does not activate the fault
	responseIDOverride string // when set, injection response echoes this ID instead of activeID
	omitFaultID        bool   // when true, injection response omits the fault_id key entirely
	failEvalStatus     bool
}

func (s *stubSimulator) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /faults/{type}", func(w http.ResponseWriter, r *http.Request) {
		faultType := r.PathValue("type")
		var body struct {
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		defer s.mu.Unlock()
		if faultType == "reset" && !s.resetNoop {
			s.activeID = ""
			s.activeType = ""
		} else if faultType != "reset" && !s.injectNoop {
			s.activeID = fmt.Sprintf("fault-%d", time.Now().UnixNano())
			s.activeType = faultType
		}
		w.Header().Set("Content-Type", "application/json")
		echoID := s.activeID
		if s.responseIDOverride != "" {
			echoID = s.responseIDOverride
		}
		resp := map[string]any{
			"status":     "injected",
			"fault_type": faultType,
		}
		if !s.omitFaultID {
			resp["fault_id"] = echoID
		}
		json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("GET /eval/status", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.failEvalStatus {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"active_fault_id":   s.activeID,
			"active_fault_type": s.activeType,
			"injected_at":       time.Now().Unix(),
			"params":            map[string]any{},
		})
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/v1/investigations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"diagnosis": map[string]any{
				"likely_cause":            "Inference Request Queue Saturation",
				"confidence":              "HIGH",
				"alternatives_considered": []string{"KV Cache Exhaustion & Request Preemption (confidence 30%)"},
			},
		})
	})
	return mux
}

// newTestRunner builds a TrialRunner pointed at a stubbed simulator+API.
func newTestRunner(t *testing.T, sim *stubSimulator) *TrialRunner {
	t.Helper()
	server := httptest.NewServer(sim.handler())
	t.Cleanup(server.Close)

	cfg := EvaluationConfig{
		SimulatorURL:        server.URL,
		PrometheusURL:       "http://127.0.0.1:1", // placeholder; API URL derived below
		TrialsPerScenario:   1,
		HealthyTrials:       0,
		InvestigationWindow: time.Minute,
		BaselineWindow:      5 * time.Minute,
	}
	tr, err := NewTrialRunner(cfg)
	if err != nil {
		t.Fatalf("NewTrialRunner: %v", err)
	}
	// Point both clients at the stub (NewTrialRunner derives the API URL from
	// the Prometheus URL only for the localhost:9090 special case).
	tr.simClient.baseURL = server.URL
	tr.apiClient.baseURL = server.URL
	return tr
}

// TestNewTrialRunnerAPIBaseURL pins down how the Fathom API base URL is
// derived at construction time:
//  1. the historical special case (PrometheusURL == localhost:9090 maps to
//     localhost:8080) is preserved, because existing callers rely on it;
//  2. an explicit APIBaseURL always wins, so a frozen benchmark can point at
//     a freshly built backend on a non-default port.
func TestNewTrialRunnerAPIBaseURL(t *testing.T) {
	tests := []struct {
		name          string
		prometheusURL string
		apiBaseURL    string
		want          string
	}{
		{
			name:          "localhost prometheus derives default API URL",
			prometheusURL: "http://localhost:9090",
			apiBaseURL:    "",
			want:          "http://localhost:8080",
		},
		{
			name:          "non-localhost prometheus is used verbatim",
			prometheusURL: "http://prometheus.internal:9090",
			apiBaseURL:    "",
			want:          "http://prometheus.internal:9090",
		},
		{
			name:          "explicit APIBaseURL overrides derived URL",
			prometheusURL: "http://localhost:9090",
			apiBaseURL:    "http://localhost:8083",
			want:          "http://localhost:8083",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr, err := NewTrialRunner(EvaluationConfig{
				PrometheusURL: tt.prometheusURL,
				APIBaseURL:    tt.apiBaseURL,
			})
			if err != nil {
				t.Fatalf("NewTrialRunner: %v", err)
			}
			if tr.apiClient.baseURL != tt.want {
				t.Errorf("apiClient.baseURL = %q, want %q", tr.apiClient.baseURL, tt.want)
			}
		})
	}
}

func TestRunnerGroundTruthMissingFaultIDFailsTrialByDefault(t *testing.T) {
	sim := &stubSimulator{omitFaultID: true}
	tr := newTestRunner(t, sim)
	// Default config: AllowMissingFaultID is false (strict mode).

	trial, _ := tr.runSingleTrial(context.Background(), FaultQueueSpike, map[string]any{}, 1, 42, rand.New(rand.NewSource(42)))
	if trial.Error == "" {
		t.Fatal("expected trial to FAIL when injection response omits fault_id in strict mode, got Error=\"\"")
	}
	if !strings.Contains(trial.Error, "ground-truth assertion failed") {
		t.Errorf("Error = %q, want prefix 'ground-truth assertion failed'", trial.Error)
	}
	if !strings.Contains(trial.Error, "omitted fault_id") {
		t.Errorf("Error = %q, want missing-fault_id detail", trial.Error)
	}
}

func TestRunnerGroundTruthMissingFaultIDCompatModePasses(t *testing.T) {
	sim := &stubSimulator{omitFaultID: true}
	tr := newTestRunner(t, sim)
	// Explicit legacy-compat opt-in: a missing fault_id degrades to the
	// type-only check instead of failing the trial.
	tr.cfg.AllowMissingFaultID = true

	trial, _ := tr.runSingleTrial(context.Background(), FaultQueueSpike, map[string]any{}, 1, 42, rand.New(rand.NewSource(42)))
	if trial.Error != "" {
		t.Fatalf("expected trial to PASS in AllowMissingFaultID compat mode, got Error=%q", trial.Error)
	}
}

func TestRunnerGroundTruthTypeMismatchFailsTrial(t *testing.T) {
	sim := &stubSimulator{}
	tr := newTestRunner(t, sim)

	// Simulate a simulator that reports the WRONG active fault type after
	// injection (e.g. a stale/failed injection). Use injectNoop so the
	// injection handler doesn't overwrite our pre-set active fault.
	sim.mu.Lock()
	sim.activeType = "kv_exhaustion" // runner will inject queue_spike
	sim.injectNoop = true
	sim.mu.Unlock()

	trial, _ := tr.runSingleTrial(context.Background(), FaultQueueSpike, map[string]any{}, 1, 42, rand.New(rand.NewSource(42)))
	if trial.Error == "" {
		t.Fatal("expected trial to fail on ground-truth type mismatch, got Error=\"\"")
	}
	if !strings.Contains(trial.Error, "ground-truth assertion failed") {
		t.Errorf("Error = %q, want prefix 'ground-truth assertion failed'", trial.Error)
	}
	if !strings.Contains(trial.Error, "does not match intended") {
		t.Errorf("Error = %q, want mismatch detail", trial.Error)
	}
}

func TestRunnerGroundTruthIDMismatchFailsTrial(t *testing.T) {
	sim := &stubSimulator{}
	tr := newTestRunner(t, sim)

	// Injection returns an ID, but eval/status reports a different one.
	// responseIDOverride makes the injection response echo "fault-injected-1"
	// while eval/status still reports "fault-stale-999".
	sim.mu.Lock()
	sim.activeID = "fault-stale-999"
	sim.activeType = "queue_spike"
	sim.responseIDOverride = "fault-injected-1"
	sim.mu.Unlock()

	trial, _ := tr.runSingleTrial(context.Background(), FaultQueueSpike, map[string]any{}, 1, 42, rand.New(rand.NewSource(42)))
	if trial.Error == "" {
		t.Fatal("expected trial to fail on fault-ID mismatch")
	}
	if !strings.Contains(trial.Error, "does not match injected ID") {
		t.Errorf("Error = %q, want ID-mismatch detail", trial.Error)
	}
}

func TestRunnerGroundTruthHealthyTrialWithActiveFaultFails(t *testing.T) {
	sim := &stubSimulator{}
	tr := newTestRunner(t, sim)

	// Reset is a no-op, so a leftover fault stays active despite the
	// healthy trial's reset — the pre-diagnosis assertion must fail.
	sim.mu.Lock()
	sim.activeID = "fault-stuck-1"
	sim.activeType = "queue_spike"
	sim.resetNoop = true
	sim.mu.Unlock()

	trial, _ := tr.runSingleTrial(context.Background(), FaultHealthy, map[string]any{}, 1, 42, rand.New(rand.NewSource(42)))
	if trial.Error == "" {
		t.Fatal("expected healthy trial to fail when a fault is still active after reset")
	}
	if !strings.Contains(trial.Error, "ground-truth assertion failed") {
		t.Errorf("Error = %q, want ground-truth prefix", trial.Error)
	}
}

func TestRunnerGroundTruthHappyPathPasses(t *testing.T) {
	sim := &stubSimulator{}
	tr := newTestRunner(t, sim)

	// Also verify the post-trial cleared-check path in runScenarioTrials.
	trials, _ := tr.runScenarioTrials(context.Background(), FaultQueueSpike, 1)
	if len(trials) != 1 {
		t.Fatalf("got %d trials, want 1", len(trials))
	}
	if trials[0].Error != "" {
		t.Fatalf("happy-path trial has Error = %q", trials[0].Error)
	}
}

func TestRunnerGroundTruthUnclearedFaultAfterTrialFailsTrial(t *testing.T) {
	sim := &stubSimulator{}
	tr := newTestRunner(t, sim)

	// Make the stub's reset a no-op so the fault stays active after the
	// trial; the post-trial cleared-check must attribute the failure to the
	// trial that just completed.
	sim.mu.Lock()
	sim.resetNoop = true
	sim.mu.Unlock()

	trials, _ := tr.runScenarioTrials(context.Background(), FaultQueueSpike, 1)
	if len(trials) != 1 {
		t.Fatalf("got %d trials, want 1", len(trials))
	}
	if trials[0].Error == "" || !strings.Contains(trials[0].Error, "ground-truth assertion failed") {
		t.Errorf("Error = %q, want 'ground-truth assertion failed' (uncleared fault)", trials[0].Error)
	}
}

// ---------------------------------------------------------------------------
// EvalStatusResponse contract test.
// ---------------------------------------------------------------------------

func TestEvalStatusResponseDecodesSimulatorContract(t *testing.T) {
	// Exact payload shape from simulator/engine.py eval_status().
	payload := `{"active_fault_id": "fault-123-456", "active_fault_type": "queue_spike",
		"injected_at": 1700000000.5, "params": {"queue_factor": 4.0}}`
	var status EvalStatusResponse
	if err := json.Unmarshal([]byte(payload), &status); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if status.ActiveFaultID != "fault-123-456" {
		t.Errorf("ActiveFaultID = %q", status.ActiveFaultID)
	}
	if status.ActiveFaultType != "queue_spike" {
		t.Errorf("ActiveFaultType = %q", status.ActiveFaultType)
	}
	if status.InjectedAt != 1700000000.5 {
		t.Errorf("InjectedAt = %v", status.InjectedAt)
	}
}

func TestEvalStatusResponseNullInjectedAt(t *testing.T) {
	// injected_at: null (no fault) must decode to 0 without error.
	payload := `{"active_fault_id": "", "active_fault_type": "", "injected_at": null, "params": {}}`
	var status EvalStatusResponse
	if err := json.Unmarshal([]byte(payload), &status); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if status.InjectedAt != 0 {
		t.Errorf("InjectedAt = %v, want 0 for null", status.InjectedAt)
	}
}
