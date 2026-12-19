// Package eval provides the simulation-based evaluation framework for
// measuring Fathom's diagnostic reliability.
//
// All evaluation results are SIMULATION-BASED and clearly labeled as such.
// This framework does not validate against real GPU hardware or live vLLM.
package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"runtime"
	"runtime/pprof"
	"sync"
	"time"

	"github.com/grafene/fathom/internal/engine"
)

// TrialRunner runs evaluation trials against the simulator.
type TrialRunner struct {
	cfg        EvaluationConfig
	client     *http.Client
	simClient  *SimulatorClient
	apiClient  *APIClient
	results    []TrialResult
	benchmarks []ResourceBenchmark
	mu         sync.Mutex
}

// SimulatorClient interacts with the simulator's fault injection API.
type SimulatorClient struct {
	baseURL string
	client  *http.Client
}

// APIClient interacts with Fathom's investigation API.
type APIClient struct {
	baseURL string
	client  *http.Client
}

// FaultInjectionRequest represents a fault injection request.
type FaultInjectionRequest struct {
	Type   string         `json:"type"`
	Params map[string]any `json:"params,omitempty"`
}

// FaultInjectionResponse represents a fault injection response.
type FaultInjectionResponse struct {
	FaultID string `json:"fault_id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// EvalStatusResponse represents the simulator's evaluation status endpoint.
type EvalStatusResponse struct {
	ActiveFaultID   string         `json:"active_fault_id"`
	ActiveFaultType string         `json:"active_fault_type"`
	InjectedAt      float64        `json:"injected_at"`
	Params          map[string]any `json:"params"`
}

// NewTrialRunner creates a new trial runner.
func NewTrialRunner(cfg EvaluationConfig) (*TrialRunner, error) {
	tr := &TrialRunner{
		cfg: cfg,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}

	tr.simClient = &SimulatorClient{
		baseURL: cfg.SimulatorURL,
		client:  tr.client,
	}

	// Fathom API runs on same host as Prometheus in deployment (port 8080)
	// We construct the API URL from the Prometheus URL unless explicitly set.
	apiBaseURL := cfg.PrometheusURL
	if apiBaseURL == "http://localhost:9090" {
		apiBaseURL = "http://localhost:8080"
	}
	if cfg.APIBaseURL != "" {
		apiBaseURL = cfg.APIBaseURL
	}
	tr.apiClient = &APIClient{
		baseURL: apiBaseURL,
		client:  tr.client,
	}

	return tr, nil
}

// RunEvaluation runs the full evaluation suite.
func (tr *TrialRunner) RunEvaluation(ctx context.Context) (*EvaluationSummary, error) {
	log.Printf("Starting evaluation with config: %+v", tr.cfg)

	// Verify simulator is reachable
	if err := tr.checkSimulatorHealth(ctx); err != nil {
		return nil, fmt.Errorf("simulator health check failed: %w", err)
	}

	// Verify Fathom API is reachable
	if err := tr.checkAPIHealth(ctx); err != nil {
		return nil, fmt.Errorf("API health check failed: %w", err)
	}

	// Run scenarios
	allTrials := make(map[FaultType][]TrialResult)
	allBenchmarks := make([]ResourceBenchmark, 0)

	// Run healthy trials first
	log.Printf("Running %d healthy operation trials...", tr.cfg.HealthyTrials)
	healthyTrials, healthyBenchmarks := tr.runScenarioTrials(ctx, FaultHealthy, tr.cfg.HealthyTrials)
	allTrials[FaultHealthy] = healthyTrials
	allBenchmarks = append(allBenchmarks, healthyBenchmarks...)

	// Run fault scenarios
	for _, faultType := range tr.cfg.Scenarios {
		log.Printf("Running %d trials for scenario: %s", tr.cfg.TrialsPerScenario, faultType)
		trials, benchmarks := tr.runScenarioTrials(ctx, faultType, tr.cfg.TrialsPerScenario)
		allTrials[faultType] = trials
		allBenchmarks = append(allBenchmarks, benchmarks...)
	}

	// Compute scenario metrics
	scenarioMetrics := make(map[FaultType]ScenarioMetrics)
	for ft, trials := range allTrials {
		scenarioMetrics[ft] = CalculateScenarioMetrics(ft, trials)
	}

	// Overall metrics
	overallMetrics := OverallMetricsFromScenarios(scenarioMetrics)

	// Confusion matrix
	confusionMatrix := BuildConfusionMatrix(allTrials)

	// Flatten all trials for CSV
	var allTrialsFlat []TrialResult
	for _, trials := range allTrials {
		allTrialsFlat = append(allTrialsFlat, trials...)
	}

	summary := &EvaluationSummary{
		Timestamp:        time.Now(),
		SimulatorVersion: tr.getSimulatorVersion(ctx),
		TotalTrials:      len(allTrialsFlat),
		ScenarioMetrics:  scenarioMetrics,
		OverallMetrics:   overallMetrics,
		ConfusionMatrix:  confusionMatrix,
	}

	tr.results = allTrialsFlat
	tr.benchmarks = allBenchmarks

	return summary, nil
}

func (tr *TrialRunner) checkSimulatorHealth(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", tr.cfg.SimulatorURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := tr.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("simulator health check returned %d", resp.StatusCode)
	}
	return nil
}

func (tr *TrialRunner) checkAPIHealth(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", tr.apiClient.baseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := tr.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API health check returned %d", resp.StatusCode)
	}
	return nil
}

func (tr *TrialRunner) getSimulatorVersion(ctx context.Context) string {
	req, err := http.NewRequestWithContext(ctx, "GET", tr.cfg.SimulatorURL+"/version", nil)
	if err != nil {
		return "unknown"
	}
	resp, err := tr.client.Do(req)
	if err != nil {
		return "unknown"
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "unknown"
	}
	return v.Version
}

// Export returns the collected trial results and resource benchmarks from the
// most recent RunEvaluation call.
func (tr *TrialRunner) Export() ([]TrialResult, []ResourceBenchmark) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	results := make([]TrialResult, len(tr.results))
	copy(results, tr.results)
	benchmarks := make([]ResourceBenchmark, len(tr.benchmarks))
	copy(benchmarks, tr.benchmarks)
	return results, benchmarks
}

func (tr *TrialRunner) runScenarioTrials(ctx context.Context, faultType FaultType, numTrials int) ([]TrialResult, []ResourceBenchmark) {
	trials := make([]TrialResult, 0, numTrials)
	benchmarks := make([]ResourceBenchmark, 0, numTrials)

	// Get fault configuration
	faultParams := faultConfig[faultType]
	if faultParams == nil {
		faultParams = map[string]any{}
	}

	for i := 0; i < numTrials; i++ {
		select {
		case <-ctx.Done():
			return trials, benchmarks
		default:
		}

		// Generate unique seed for this trial
		seed := tr.cfg.Seed + int64(i)*1000 + int64(hash(faultType))
		r := rand.New(rand.NewSource(seed))

		// Run single trial
		trial, benchmark := tr.runSingleTrial(ctx, faultType, faultParams, i+1, seed, r)
		trials = append(trials, trial)
		benchmarks = append(benchmarks, benchmark)

		// Reset simulator state between trials
		if err := tr.resetSimulator(ctx); err != nil {
			log.Printf("Warning: failed to reset simulator after trial %d: %v", i+1, err)
		}

		// Ground truth: the fault must be cleared before the next trial.
		// Attribute the failure to the trial that just ran so it is excluded
		// from diagnostic-accuracy denominators but counted in completion
		// reporting; the next trial is not started on an uncleared state.
		if trial.Error == "" {
			if err := tr.assertNoActiveFault(ctx, fmt.Sprintf("trial %d", i+1)); err != nil {
				log.Printf("Trial %d: ground-truth assertion failed (fault not cleared): %v", i+1, err)
				trial.Error = "ground-truth assertion failed: " + err.Error()
				trials[len(trials)-1] = trial
			}
		}

		// Small delay between trials to let metrics settle
		time.Sleep(500 * time.Millisecond)
	}

	return trials, benchmarks
}

func (tr *TrialRunner) runSingleTrial(ctx context.Context, faultType FaultType, params map[string]any, trialNum int, seed int64, r *rand.Rand) (TrialResult, ResourceBenchmark) {
	injectedAt := time.Now()

	// Inject fault (or ensure healthy state)
	var faultID string
	if faultType != FaultHealthy {
		resp, err := tr.simClient.InjectFault(ctx, faultType, params)
		if err != nil {
			return TrialResult{
				TrialID:    trialNum,
				FaultType:  faultType,
				Seed:       seed,
				InjectedAt: injectedAt,
				Error:      fmt.Sprintf("fault injection failed: %v", err),
			}, ResourceBenchmark{Scenario: faultType}
		}
		faultID = resp.FaultID
		log.Printf("Trial %d: Injected fault %s (ID: %s)", trialNum, faultType, faultID)

		// Ground truth: verify the simulator's active fault matches this trial.
		if err := tr.verifyInjectedFault(ctx, trialNum, faultType, faultID); err != nil {
			return TrialResult{
				TrialID:    trialNum,
				FaultType:  faultType,
				Seed:       seed,
				InjectedAt: injectedAt,
				Error:      "ground-truth assertion failed: " + err.Error(),
			}, ResourceBenchmark{Scenario: faultType}
		}
	} else {
		// For healthy, ensure simulator is in clean state (no active fault).
		if err := tr.resetSimulator(ctx); err != nil {
			return TrialResult{
				TrialID:    trialNum,
				FaultType:  faultType,
				Seed:       seed,
				InjectedAt: injectedAt,
				Error:      "ground-truth assertion failed: healthy reset: " + err.Error(),
			}, ResourceBenchmark{Scenario: faultType}
		}
		// Ground truth: healthy trials must have no active fault before diagnosis.
		if err := tr.assertNoActiveFault(ctx, fmt.Sprintf("healthy trial %d", trialNum)); err != nil {
			return TrialResult{
				TrialID:    trialNum,
				FaultType:  faultType,
				Seed:       seed,
				InjectedAt: injectedAt,
				Error:      "ground-truth assertion failed: " + err.Error(),
			}, ResourceBenchmark{Scenario: faultType}
		}
	}

	// Wait for fault to manifest in metrics (simulator tick + Prometheus scrape)
	time.Sleep(time.Duration(2+r.Intn(3)) * time.Second)

	// Run investigation with resource profiling
	diagnosedAt := time.Now()
	diagnosis, cpuMs, peakMemMB, avgMemMB, investigationTime, err := tr.runInvestigationWithProfiling(ctx)
	diagnosedAt = time.Now() // Actual diagnosis time

	detectionDelay := diagnosedAt.Sub(injectedAt)

	trial := TrialResult{
		TrialID:        trialNum,
		FaultType:      faultType,
		Seed:           seed,
		InjectedAt:     injectedAt,
		DiagnosedAt:    diagnosedAt,
		DetectionDelay: detectionDelay,
		Status:         diagnosis.Status,
		LikelyCause:    diagnosis.LikelyCause,
		Confidence:     diagnosis.Confidence,
		Alternatives:   diagnosis.Alternatives,
		CorrectTop1:    false,
		CorrectTop3:    false,
		Error:          "",
	}

	if err != nil {
		trial.Error = err.Error()
	} else {
		// Evaluate correctness — Status is authoritative (same logic as the
		// aggregator in CalculateScenarioMetrics).
		expected := ExpectedDiagnosis[faultType]
		if faultType == FaultHealthy {
			// Healthy trial is correct when no incident is determined
			// (NO_INCIDENT or UNDETERMINED); DETERMINED = false positive.
			trial.CorrectTop1 = trial.Status != engine.StatusIncidentDetermined
			trial.CorrectTop3 = trial.CorrectTop1
		} else {
			// Fault trial: correct requires DETERMINED + matching cause (or
			// reachable via alternatives). UNDETERMINED/NO_INCIDENT never credit.
			if trial.Status == engine.StatusIncidentDetermined {
				trial.CorrectTop1 = (trial.LikelyCause == expected)
			}
			trial.CorrectTop3 = trial.CorrectTop1
			if trial.Status == engine.StatusIncidentDetermined {
				for _, alt := range trial.Alternatives {
					if normalizeDiagnosis(alt) == expected {
						trial.CorrectTop3 = true
						break
					}
				}
			}
		}
	}

	benchmark := ResourceBenchmark{
		Scenario:           faultType,
		AvgWallClockMs:     cpuMs, // This is wall-clock, not CPU time
		PeakGoRuntimeSysMB: peakMemMB,
		AvgGoRuntimeSysMB:  avgMemMB,
		InvestigationTime:  investigationTime,
	}

	return trial, benchmark
}

func (tr *TrialRunner) runInvestigationWithProfiling(ctx context.Context) (*engine.Diagnosis, int64, int64, int64, time.Duration, error) {
	// CPU profiling
	cpuProf, err := os.CreateTemp("", "cpu-*.prof")
	if err != nil {
		return nil, 0, 0, 0, 0, err
	}
	defer os.Remove(cpuProf.Name())
	pprof.StartCPUProfile(cpuProf)
	defer pprof.StopCPUProfile()

	// Memory profiling
	memProf, err := os.CreateTemp("", "mem-*.prof")
	if err != nil {
		return nil, 0, 0, 0, 0, err
	}
	defer os.Remove(memProf.Name())

	start := time.Now()
	var rssStart, rssEnd uint64

	// Get initial memory
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	rssStart = m.Sys

	// Run investigation via API
	diag, err := tr.apiClient.RunInvestigation(ctx, tr.cfg.InvestigationWindow, tr.cfg.BaselineWindow, tr.cfg.AnomalyThreshold)

	elapsed := time.Since(start)

	runtime.ReadMemStats(&m)
	rssEnd = m.Sys

	// Wall-clock time (not CPU time - would need profile parsing for actual CPU time)
	wallClockMs := int64(elapsed.Milliseconds())

	peakMemMB := int64(rssEnd / 1024 / 1024)
	avgMemMB := int64((rssStart + rssEnd) / 2 / 1024 / 1024)

	// Write memory profile
	runtime.GC()
	pprof.WriteHeapProfile(memProf)

	return diag, wallClockMs, peakMemMB, avgMemMB, elapsed, err
}

func (tr *TrialRunner) resetSimulator(ctx context.Context) error {
	return tr.simClient.Reset(ctx)
}

// verifyInjectedFault checks the simulator's ground-truth status immediately
// after a fault injection, for the fault-injection path of a single trial.
// The active fault type must match the intended trial; the active fault ID
// must match the ID returned by the injection endpoint. A missing fault_id
// (older simulator build) FAILS the assertion unless the explicit
// compatibility opt-in AllowMissingFaultID is set, in which case the check
// degrades to a type-only verification with a warning log.
func (tr *TrialRunner) verifyInjectedFault(ctx context.Context, trialNum int, faultType FaultType, injectedFaultID string) error {
	status, err := tr.simClient.GetEvalStatus(ctx)
	if err != nil {
		return fmt.Errorf("could not read ground-truth status after injection: %w", err)
	}

	if status.ActiveFaultType != string(faultType) {
		return fmt.Errorf("active fault type %q does not match intended %q", status.ActiveFaultType, faultType)
	}
	if injectedFaultID != "" && status.ActiveFaultID != injectedFaultID {
		return fmt.Errorf("active fault ID %q does not match injected ID %q", status.ActiveFaultID, injectedFaultID)
	}
	if injectedFaultID == "" {
		if !tr.cfg.AllowMissingFaultID {
			return fmt.Errorf("injection response omitted fault_id (strict ground-truth mode); set -allow-missing-fault-id to evaluate against simulators that do not echo it")
		}
		log.Printf("Trial %d: injection response omitted fault_id; type-only ground-truth check passed (AllowMissingFaultID compat mode)", trialNum)
	}
	return nil
}

// assertNoActiveFault verifies, via the ground-truth endpoint, that the
// simulator has no active fault. Used for healthy trials (before diagnosis)
// and after every trial (post-reset). The label is only for log context.
func (tr *TrialRunner) assertNoActiveFault(ctx context.Context, label string) error {
	status, err := tr.simClient.GetEvalStatus(ctx)
	if err != nil {
		return fmt.Errorf("could not read ground-truth status (%s): %w", label, err)
	}
	if status.ActiveFaultID != "" || status.ActiveFaultType != "" {
		return fmt.Errorf("%s: simulator still has an active fault (id=%q, type=%q)", label, status.ActiveFaultID, status.ActiveFaultType)
	}
	return nil
}

// SimulatorClient methods
func (sc *SimulatorClient) InjectFault(ctx context.Context, faultType FaultType, params map[string]any) (*FaultInjectionResponse, error) {
	body, err := json.Marshal(map[string]any{
		"type":   string(faultType),
		"params": params,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", sc.baseURL+"/faults/"+string(faultType), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := sc.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result FaultInjectionResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (sc *SimulatorClient) Reset(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "POST", sc.baseURL+"/faults/reset", nil)
	if err != nil {
		return err
	}
	resp, err := sc.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (sc *SimulatorClient) GetEvalStatus(ctx context.Context) (*EvalStatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", sc.baseURL+"/eval/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := sc.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var status EvalStatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return nil, err
	}
	return &status, nil
}

// APIClient methods
func (ac *APIClient) RunInvestigation(ctx context.Context, investigationWindow, baselineWindow time.Duration, anomalyThreshold float64) (*engine.Diagnosis, error) {
	endTime := time.Now().UTC()
	startTime := endTime.Add(-investigationWindow)

	reqBody := map[string]any{
		"service_name": "vllm",
		"start_time":   startTime.Format(time.RFC3339),
		"end_time":     endTime.Format(time.RFC3339),
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", ac.baseURL+"/api/v1/investigations", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ac.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API returned %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var result struct {
		Diagnosis engine.Diagnosis `json:"diagnosis"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	return &result.Diagnosis, nil
}

func hash(s FaultType) int {
	h := 0
	for i := 0; i < len(s); i++ {
		h = h*31 + int(s[i])
	}
	return h
}
