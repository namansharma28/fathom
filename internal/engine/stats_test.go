package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/grafene/fathom/internal/collector"
)

// Series is re-exported for the httptest fixtures below.
type Series = collector.Series

func testGate() GateConfig {
	return GateConfig{AnomalyThreshold: 50.0}
}

func testTelemetryOpts(keys ...collector.SignalKey) collector.TelemetryOptions {
	return collector.TelemetryOptions{
		InvestigationDuration: 100 * time.Second,
		BaselineDuration:      100 * time.Second,
		ScrapeInterval:        5 * time.Second,
		Keys:                  keys,
	}
}

// ---------------------------------------------------------------------
// ComputeHistogramStats
// ---------------------------------------------------------------------

func TestComputeHistogramStats(t *testing.T) {
	res := collector.HistogramResult{
		Count: 100,
		Sum:   40,
		Buckets: []collector.HistogramBucket{
			{Le: 0.1, Count: 10},
			{Le: 0.5, Count: 50},
			{Le: 1.0, Count: 90},
			{Le: math.Inf(1), Count: 100},
		},
	}
	stats := ComputeHistogramStats(res, collector.SignalTTFTP95, "TTFT P95", "seconds",
		time.Unix(100, 0), time.Unix(200, 0))

	if !stats.HistogramSource {
		t.Error("expected HistogramSource=true")
	}
	if stats.PreAggregated {
		t.Error("expected PreAggregated=false")
	}
	// mean = 40/100 = 0.4
	if math.Abs(stats.Mean-0.4) > 1e-9 {
		t.Errorf("mean: want 0.4, got %v", stats.Mean)
	}
	if math.Abs(stats.P50-0.5) > 1e-9 {
		t.Errorf("p50: want 0.5, got %v", stats.P50)
	}
	if math.Abs(stats.P95-1.0) > 1e-9 {
		t.Errorf("p95: want 1.0, got %v", stats.P95)
	}
	if stats.Count != 100 {
		t.Errorf("count: want 100, got %d", stats.Count)
	}
	// Max: observations in +Inf bucket -> should be nil (unknown)
	if stats.Max != nil {
		t.Errorf("max: want nil (observations in +Inf bucket), got %v", *stats.Max)
	}
	// StdDev: histogram source has unknown variance
	if stats.StdDev != nil {
		t.Errorf("stddev: want nil (unknown), got %v", *stats.StdDev)
	}
}

// ---------------------------------------------------------------------
// CompareWindows StatSource wiring
// ---------------------------------------------------------------------

func TestCompareWindowsStatSource(t *testing.T) {
	cases := []struct {
		name       string
		base       WindowStats
		inc        WindowStats
		wantSource string
	}{
		{
			name:       "histogram on incident",
			base:       WindowStats{Mean: 1},
			inc:        WindowStats{Mean: 2, HistogramSource: true},
			wantSource: "mixed_histogram_and_gauge",
		},
		{
			name:       "histogram on baseline only",
			base:       WindowStats{Mean: 1, HistogramSource: true},
			inc:        WindowStats{Mean: 2},
			wantSource: "mixed_histogram_and_gauge",
		},
		{
			name:       "histogram on both",
			base:       WindowStats{Mean: 1, HistogramSource: true},
			inc:        WindowStats{Mean: 2, HistogramSource: true},
			wantSource: "histogram_buckets",
		},
		{
			name:       "pre-aggregated gauge",
			base:       WindowStats{Mean: 1},
			inc:        WindowStats{Mean: 2, PreAggregated: true},
			wantSource: "pre_aggregated_gauge",
		},
		{
			name:       "raw observations",
			base:       WindowStats{Mean: 1},
			inc:        WindowStats{Mean: 2},
			wantSource: "raw_observations",
		},
		{
			name:       "histogram wins over preaggregated",
			base:       WindowStats{Mean: 1, PreAggregated: true},
			inc:        WindowStats{Mean: 2, HistogramSource: true},
			wantSource: "mixed_histogram_and_gauge",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareWindows(tc.base, tc.inc)
			if got.StatSource != tc.wantSource {
				t.Errorf("StatSource: want %q, got %q", tc.wantSource, got.StatSource)
			}
		})
	}
}

// TestCompareWindowsPreservesDeltaMath: the StatSource wiring must not alter
// the evaluator-consumed fields (PctChangeMean, PctChangeP95, ZScore).
func TestCompareWindowsPreservesDeltaMath(t *testing.T) {
	stddev := 0.5
	base := WindowStats{Mean: 2.0, P95: 1.0, StdDev: &stddev}
	inc := WindowStats{Mean: 4.0, P95: 2.0, HistogramSource: true}

	got := CompareWindows(base, inc)
	if math.Abs(got.PctChangeMean-100.0) > 1e-9 {
		t.Errorf("PctChangeMean: want 100, got %v", got.PctChangeMean)
	}
	if math.Abs(got.PctChangeP95-100.0) > 1e-9 {
		t.Errorf("PctChangeP95: want 100, got %v", got.PctChangeP95)
	}
	// z = (4-2)/0.5 = 4
	if got.ZScore == nil || math.Abs(*got.ZScore-4.0) > 1e-9 {
		t.Errorf("ZScore: want 4, got %v", got.ZScore)
	}
	if got.StatSource != "mixed_histogram_and_gauge" {
		t.Errorf("StatSource: want mixed_histogram_and_gauge, got %q", got.StatSource)
	}
}

// TestCompareWindowsNilStdDev: nil StdDev (e.g., histogram source) yields nil ZScore.
func TestCompareWindowsNilStdDev(t *testing.T) {
	inc := WindowStats{Mean: 4.0, P95: 2.0, HistogramSource: true}
	base := WindowStats{Mean: 2.0, P95: 1.0, StdDev: nil}

	got := CompareWindows(base, inc)
	if got.ZScore != nil {
		t.Errorf("ZScore: want nil for nil baseline stddev, got %v", *got.ZScore)
	}
}

// ---------------------------------------------------------------------
// KV cache saturation dwell probe
// ---------------------------------------------------------------------

// TestComputeStatsKVSaturationDwell: the dwell statistic must measure the
// fraction of samples at/above the 0.90 KV capacity threshold, resisting the
// preemption-cycle oscillation that drags mean and P95 below absolute gates.
func TestComputeStatsKVSaturationDwell(t *testing.T) {
	// Real incident-window samples from a scenario-B run (UTC 23:20–23:21):
	// mean 0.853, P95 0.946 — both below their absolute gates — while the
	// cache spends 68% of the window at/above 0.90.
	samples := []float64{0.0355, 0.931, 0.9455, 0.847, 0.905, 0.9095, 0.943, 0.8015, 0.9085, 0.946, 0.9045, 0.952, 0.859, 0.813, 0.91, 0.9315, 0.9225, 0.818, 0.923}
	start := time.Unix(1000, 0)
	series := collector.SignalSeries{Key: collector.SignalKVCacheUsage, Observations: make([]collector.Observation, 0, len(samples))}
	for i, v := range samples {
		series.Observations = append(series.Observations, collector.Observation{
			Timestamp: start.Add(time.Duration(i) * 5 * time.Second),
			Value:     v,
		})
	}
	stats := ComputeStats(series, start, start.Add(time.Duration(len(samples))*5*time.Second))

	if stats.SaturationDwell == nil {
		t.Fatal("expected SaturationDwell for KV cache usage series")
	}
	// 13 of 19 samples >= 0.90.
	if math.Abs(*stats.SaturationDwell-13.0/19.0) > 1e-9 {
		t.Errorf("SaturationDwell: want %v, got %v", 13.0/19.0, *stats.SaturationDwell)
	}
	// Sanity: this window defeats both absolute probes.
	if stats.Mean > 0.90 {
		t.Errorf("fixture drift: mean %v no longer below 0.90 gate", stats.Mean)
	}
	if stats.P95 > 0.95 {
		t.Errorf("fixture drift: p95 %v no longer below 0.95 gate", stats.P95)
	}

	// Steady low cache: dwell must be 0, not nil (samples exist).
	low := collector.SignalSeries{Key: collector.SignalKVCacheUsage, Observations: []collector.Observation{
		{Timestamp: start, Value: 0.1},
		{Timestamp: start.Add(5 * time.Second), Value: 0.2},
	}}
	lowStats := ComputeStats(low, start, start.Add(10*time.Second))
	if lowStats.SaturationDwell == nil || *lowStats.SaturationDwell != 0 {
		t.Errorf("low cache dwell: want 0, got %v", lowStats.SaturationDwell)
	}

	// Non-capacity signals must not claim a dwell statistic.
	other := collector.SignalSeries{Key: collector.SignalQueueDepth, Observations: []collector.Observation{
		{Timestamp: start, Value: 0.95},
	}}
	otherStats := ComputeStats(other, start, start.Add(5*time.Second))
	if otherStats.SaturationDwell != nil {
		t.Errorf("queue depth dwell: want nil, got %v", *otherStats.SaturationDwell)
	}
}

// TestEvaluatorKVCacheDwellProbe: oscillating saturation (mean and P95 below
// their absolute gates) must still fire the KV finding via the dwell probe.
func TestEvaluatorKVCacheDwellProbe(t *testing.T) {
	dwell := 13.0 / 19.0 // 68% of window at/above 0.90
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {
			Key: collector.SignalKVCacheUsage, Friendly: "KV Cache Usage", Unit: "ratio",
			BaselineMean: 0.044, IncidentMean: 0.853, IncidentP95: 0.946,
			SaturationDwell: &dwell,
		},
		collector.SignalTPOTP95: {
			Key: collector.SignalTPOTP95, Friendly: "Time per Output Token (P95)", Unit: "seconds",
			BaselineP95: 0.0243, IncidentP95: 0.50, PctChangeP95: 1961.9,
		},
		collector.SignalPreemptions: {
			Key: collector.SignalPreemptions, Friendly: "Request Preemptions", Unit: "preemptions/step",
			BaselineMean: 0, IncidentMean: 1.4,
		},
	}
	evaluator := &HypothesisEvaluator{AnomalyThreshold: 50}
	diag := evaluator.Evaluate(deltas)

	if diag.LikelyCause != "KV Cache Exhaustion & Request Preemption" {
		t.Fatalf("expected KV cache exhaustion, got %q (confidence %s)", diag.LikelyCause, diag.Confidence)
	}
	if diag.Confidence != "HIGH" {
		t.Errorf("expected HIGH confidence (0.30 dwell + 0.30 TPOT + 0.15 preemptions = 0.75), got %q", diag.Confidence)
	}

	// The KV finding must disclose the dwell measurement.
	foundDwell := false
	for _, f := range diag.Findings {
		if f.MetricName == "vllm:kv_cache_usage_perc" && strings.Contains(f.Observation, "68% of the incident window") {
			foundDwell = true
		}
	}
	if !foundDwell {
		t.Error("expected KV finding citing dwell fraction of the incident window")
	}

	// Preemption evidence must appear.
	foundPreempt := false
	for _, f := range diag.Findings {
		if f.MetricName == "vllm:num_preemptions_total" && f.Relevance == Supports {
			foundPreempt = true
		}
	}
	if !foundPreempt {
		t.Error("expected preemption finding as supporting evidence")
	}
}

// TestEvaluatorKVCacheBelowDwellGate: transient excursions must NOT fire the
// dwell probe — a genuine momentary spike (< 50% dwell) with flat TPOT and no
// preemptions must leave KV exhaustion LOW.
func TestEvaluatorKVCacheBelowDwellGate(t *testing.T) {
	lowDwell := 0.2 // one-in-five samples; not sustained saturation
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {
			Key: collector.SignalKVCacheUsage, Unit: "ratio",
			BaselineMean: 0.4, IncidentMean: 0.75, IncidentP95: 0.93,
			SaturationDwell: &lowDwell,
		},
	}
	evaluator := &HypothesisEvaluator{AnomalyThreshold: 50}
	diag := evaluator.Evaluate(deltas)

	// Find the KV hypothesis among the alternatives (its confidence must be LOW).
	for _, alt := range diag.Alternatives {
		if strings.Contains(alt, "KV Cache Exhaustion") && !strings.Contains(alt, "(confidence 0%)") {
			// Confidence is rendered as an integer percentage; 30%/15% would show.
			if !strings.Contains(alt, "confidence 0%") {
				t.Errorf("KV hypothesis should score 0 without dwell/TPOT/preemptions, got %q", alt)
			}
		}
	}
	if diag.LikelyCause == "KV Cache Exhaustion & Request Preemption" && diag.Confidence != "LOW" {
		t.Errorf("transient KV excursion must not gain confidence, got %s", diag.Confidence)
	}
}

// ---------------------------------------------------------------------
// Evaluator compatibility with histogram-derived deltas
// ---------------------------------------------------------------------

// TestEvaluatorFiresOnHistogramDeltas: hypothesis gates must still fire when
// the deltas were computed from histogram-sourced stats (identical numbers).
func TestEvaluatorFiresOnHistogramDeltas(t *testing.T) {
	z5 := 5.0
	z4 := 4.0
	// Queue saturation: queue mean jumps, TTFT P95 jumps, TPOT flat, running high.
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalQueueDepth:  {Key: collector.SignalQueueDepth, PctChangeMean: 200, ZScore: &z5, IncidentMean: 15, BaselineMean: 5, Unit: "requests"},
		collector.SignalTTFTP95:     {Key: collector.SignalTTFTP95, PctChangeP95: 150, ZScore: &z4, IncidentP95: 2.5, BaselineP95: 1.0, StatSource: "histogram_buckets", Unit: "seconds"},
		collector.SignalTPOTP95:     {Key: collector.SignalTPOTP95, PctChangeMean: 2, IncidentP95: 0.05, BaselineP95: 0.049, Unit: "seconds"},
		collector.SignalRunningReqs: {Key: collector.SignalRunningReqs, IncidentMean: 30, BaselineMean: 28, Unit: "requests"},
	}
	evaluator := &HypothesisEvaluator{AnomalyThreshold: 50}
	diag := evaluator.Evaluate(deltas)

	if diag.LikelyCause != "Inference Request Queue Saturation" {
		t.Errorf("expected queue saturation, got %q (confidence %s)", diag.LikelyCause, diag.Confidence)
	}
	// Post-4C.3 score: queue-spike 0.35 + shared TTFT 0.20 = 0.55 -> MEDIUM band.
	if diag.Confidence != "MEDIUM" {
		t.Errorf("expected MEDIUM confidence, got %q", diag.Confidence)
	}
}

// ---------------------------------------------------------------------
// Phase 4C.2: two-stage detection gate + abstention
// ---------------------------------------------------------------------

// f64 returns a *float64 for v (test helper for ZScore fields).
func f64(v float64) *float64 { return &v }

// gateEvaluator builds an evaluator with the Phase 4C.2 default gate knobs
// (Z-score 2.0, abstention margin 0.10, 50% anomaly threshold).
func gateEvaluator() *HypothesisEvaluator {
	return &HypothesisEvaluator{AnomalyThreshold: 50, ZScoreThreshold: 2.0, AbstentionMargin: f64(0.10)}
}

// TestGateNoIncident: quiet telemetry (nothing above the borderline bands)
// must yield NO_INCIDENT and must not run root-cause selection as though an
// incident were present. Missing signals are skipped, not counted as healthy.
func TestGateNoIncident(t *testing.T) {
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:      {Key: collector.SignalTTFTP95, ZScore: f64(0.3), PctChangeP95: 5, Unit: "seconds"},
		collector.SignalTPOTP95:      {Key: collector.SignalTPOTP95, ZScore: f64(-0.2), PctChangeP95: -3, Unit: "seconds"},
		collector.SignalQueueDepth:   {Key: collector.SignalQueueDepth, ZScore: f64(0.1), PctChangeMean: 2, Unit: "requests"},
		collector.SignalKVCacheUsage: {Key: collector.SignalKVCacheUsage, BaselineMean: 0.05, IncidentMean: 0.06, Unit: "ratio"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusNoIncident {
		t.Fatalf("expected NO_INCIDENT, got %q", diag.Status)
	}
	if diag.LikelyCause != "" {
		t.Errorf("expected empty LikelyCause for NO_INCIDENT (Status is authoritative), got %q", diag.LikelyCause)
	}
	if len(diag.DetectionSignals) != 0 {
		t.Errorf("expected no detection signals for a healthy workload, got %v", diag.DetectionSignals)
	}
	if diag.InsufficientEvidenceReason != "" {
		t.Errorf("NO_INCIDENT must not carry an insufficient-evidence reason, got %q", diag.InsufficientEvidenceReason)
	}
}

// TestGateBorderlineUndetermined: borderline evidence (Z in [1.5,2.0) or
// |%dev| in [30,50)) must never silently become a determined incident, even
// when a hypothesis happens to lead.
func TestGateBorderlineUndetermined(t *testing.T) {
	// TTFT P95 is histogram-sourced (no Z-score) -> the gate uses the P95
	// percentage-deviation bands. |35| sits in the [30,50] borderline band.
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95: {Key: collector.SignalTTFTP95, PctChangeP95: 35, IncidentP95: 1.35, BaselineP95: 1.0, StatSource: "histogram_buckets", Unit: "seconds"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusIncidentUndetermined {
		t.Fatalf("borderline evidence must yield INCIDENT_UNDETERMINED, got %q", diag.Status)
	}
	if diag.LikelyCause != "" {
		t.Errorf("borderline evidence must not assert a cause, got %q", diag.LikelyCause)
	}
	if !strings.Contains(diag.InsufficientEvidenceReason, "borderline") {
		t.Errorf("expected the borderline wording, got %q", diag.InsufficientEvidenceReason)
	}
}

// TestGateNearTieUndetermined: clear evidence but a best-vs-second gap below
// the abstention margin -> INCIDENT_UNDETERMINED with the margin wording.
// A TTFT P95 rise alone raises prefill and config to the same score (0.20),
// leaving a zero gap well under the 0.10 margin.
func TestGateNearTieUndetermined(t *testing.T) {
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95: {Key: collector.SignalTTFTP95, PctChangeP95: 150, IncidentP95: 2.5, BaselineP95: 1.0, StatSource: "histogram_buckets", Unit: "seconds"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusIncidentUndetermined {
		t.Fatalf("near-tie (prefill 0.20 vs config 0.20, gap 0 < margin) must be UNDETERMINED, got %q", diag.Status)
	}
	if diag.LikelyCause != "" {
		t.Errorf("near-tie must not assert a cause, got %q", diag.LikelyCause)
	}
	if !strings.Contains(diag.InsufficientEvidenceReason, "abstention margin") {
		t.Errorf("expected the abstention-margin wording, got %q", diag.InsufficientEvidenceReason)
	}
}

// TestGateCounterFloor: a counter signal with a sub-event absolute change
// (tiny-baseline percentage blow-up) must be suppressed by the absolute
// floor and must not flip the gate to an incident.
func TestGateCounterFloor(t *testing.T) {
	deltas := map[collector.SignalKey]DeltaCompare{
		// +120% reads as alarming, but 0 -> 0.05/step is a sub-event delta:
		// without the floor this would classify clear on the percentage alone.
		collector.SignalPreemptions: {Key: collector.SignalPreemptions, BaselineMean: 0, IncidentMean: 0.05, PctChangeMean: 120, Unit: "preemptions/step"},
		// A genuine but small counter move (100 -> 120, +20%) is below the
		// borderline band, so it contributes no evidence either.
		collector.SignalCompletedReqs: {Key: collector.SignalCompletedReqs, BaselineMean: 100, IncidentMean: 120, PctChangeMean: 20, Unit: "requests/step"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusNoIncident {
		t.Fatalf("counter floor must suppress sub-event deltas -> NO_INCIDENT, got %q", diag.Status)
	}

	// Sanity: with a >=1/step preemption change the floor is passed and the
	// percentage path can reach clear -> an incident is indicated.
	deltas[collector.SignalPreemptions] = DeltaCompare{Key: collector.SignalPreemptions, BaselineMean: 0, IncidentMean: 3, PctChangeMean: 100, Unit: "preemptions/step"}
	diag2 := gateEvaluator().Evaluate(deltas)
	if diag2.Status == StatusNoIncident {
		t.Errorf("a genuine 3/step preemption rise should indicate an incident, got NO_INCIDENT")
	}
}

// TestGateKVCacheAbsoluteRise: a 0.04 -> 0.85 KV-cache rise is +1830% on the
// percentage path, which is misleading; the gate must classify on the
// absolute ratio rise (incident - baseline) instead of the absolute level,
// so that steady-state high utilization (e.g. 0.80 -> 0.85) does NOT fire.
func TestGateKVCacheAbsoluteRise(t *testing.T) {
	// 0.04 -> 0.85: rise 0.81 >= 0.50 -> clear evidence.
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {Key: collector.SignalKVCacheUsage, BaselineMean: 0.04, IncidentMean: 0.85, PctChangeMean: 2075, Unit: "ratio"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	// Rise 0.81 >= 0.50 -> clear incident evidence (not NO_INCIDENT).
	if diag.Status == StatusNoIncident {
		t.Fatalf("KV rise 0.04->0.85 must be clear incident evidence, got NO_INCIDENT")
	}
	// Only the KV delta is present, so every hypothesis scores 0 and the
	// verdict abstains; the gate note must cite the absolute rise.
	if diag.Status != StatusIncidentUndetermined {
		t.Fatalf("with only a KV delta the hypotheses tie at 0 -> UNDETERMINED, got %q", diag.Status)
	}
	found := false
	for _, s := range diag.DetectionSignals {
		if strings.Contains(s, "absolute rise") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the KV gate note to cite the absolute rise, got %v", diag.DetectionSignals)
	}

	// Steady-state high utilization: 0.80 -> 0.85 is a rise of only 0.05,
	// below the 0.25 borderline band. Must be NO_INCIDENT (not fired).
	flatDeltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {Key: collector.SignalKVCacheUsage, BaselineMean: 0.80, IncidentMean: 0.85, PctChangeMean: 6.25, Unit: "ratio"},
	}
	flatDiag := gateEvaluator().Evaluate(flatDeltas)
	if flatDiag.Status != StatusNoIncident {
		t.Fatalf("steady-state KV 0.80->0.85 (rise 0.05) must be NO_INCIDENT, got %q", flatDiag.Status)
	}
}

// TestGateDeterminesQueueSaturation: the queue-saturation signature (queue Z>2,
// TTFT up, TPOT flat) must reach INCIDENT_DETERMINED with the queue cause.
func TestGateDeterminesQueueSaturation(t *testing.T) {
	z5, z4 := 5.0, 4.0
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalQueueDepth:  {Key: collector.SignalQueueDepth, PctChangeMean: 200, ZScore: &z5, IncidentMean: 15, BaselineMean: 5, Unit: "requests"},
		collector.SignalTTFTP95:     {Key: collector.SignalTTFTP95, PctChangeP95: 150, ZScore: &z4, IncidentP95: 2.5, BaselineP95: 1.0, Unit: "seconds"},
		collector.SignalTPOTP95:     {Key: collector.SignalTPOTP95, PctChangeMean: 2, IncidentP95: 0.05, BaselineP95: 0.049, Unit: "seconds"},
		collector.SignalRunningReqs: {Key: collector.SignalRunningReqs, IncidentMean: 30, BaselineMean: 28, Unit: "requests"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusIncidentDetermined {
		t.Fatalf("queue saturation signature must be DETERMINED, got %q (cause %q)", diag.Status, diag.LikelyCause)
	}
	if diag.LikelyCause != "Inference Request Queue Saturation" {
		t.Errorf("expected queue saturation, got %q", diag.LikelyCause)
	}
	if diag.InsufficientEvidenceReason != "" {
		t.Errorf("determined verdict must not carry an insufficient-evidence reason, got %q", diag.InsufficientEvidenceReason)
	}
}

// TestGateDeterminesKVExhaustion: the KV-exhaustion signature (dwell >= 0.50,
// TPOT up, preemptions) must reach INCIDENT_DETERMINED with the KV cause.
func TestGateDeterminesKVExhaustion(t *testing.T) {
	dwell := 13.0 / 19.0 // 68% of window at/above 0.90
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalKVCacheUsage: {
			Key: collector.SignalKVCacheUsage, Friendly: "KV Cache Usage", Unit: "ratio",
			BaselineMean: 0.044, IncidentMean: 0.853, IncidentP95: 0.946, SaturationDwell: &dwell,
		},
		collector.SignalTPOTP95: {
			Key: collector.SignalTPOTP95, Friendly: "Time per Output Token (P95)", Unit: "seconds",
			BaselineP95: 0.0243, IncidentP95: 0.50, PctChangeP95: 1961.9,
		},
		collector.SignalPreemptions: {
			Key: collector.SignalPreemptions, Friendly: "Request Preemptions", Unit: "preemptions/step",
			BaselineMean: 0, IncidentMean: 1.4,
		},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusIncidentDetermined {
		t.Fatalf("KV exhaustion signature must be DETERMINED, got %q (cause %q)", diag.Status, diag.LikelyCause)
	}
	if diag.LikelyCause != "KV Cache Exhaustion & Request Preemption" {
		t.Errorf("expected KV cache exhaustion, got %q", diag.LikelyCause)
	}
}

// TestGateDeterminesConfigRegression: the config-regression signature (TTFT up,
// completed-request rate flat, running requests down) must reach
// INCIDENT_DETERMINED with the config cause.
func TestGateDeterminesConfigRegression(t *testing.T) {
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:       {Key: collector.SignalTTFTP95, PctChangeP95: 150, IncidentP95: 2.5, BaselineP95: 1.0, Unit: "seconds"},
		collector.SignalCompletedReqs: {Key: collector.SignalCompletedReqs, BaselineMean: 100, IncidentMean: 110, PctChangeMean: 10, Unit: "requests/step"},
		collector.SignalRunningReqs:   {Key: collector.SignalRunningReqs, BaselineMean: 20, IncidentMean: 4, PctChangeMean: -80, Unit: "requests"},
	}
	diag := gateEvaluator().Evaluate(deltas)

	if diag.Status != StatusIncidentDetermined {
		t.Fatalf("config regression signature must be DETERMINED, got %q (cause %q)", diag.Status, diag.LikelyCause)
	}
	if diag.LikelyCause != "Serving Configuration Regression" {
		t.Errorf("expected config regression, got %q", diag.LikelyCause)
	}
}

// TestGatePrefillSignature: the prefill signature (TTFT up + a genuine avg
// prompt token rise) leads to prefill with a decisive gap. The avg-prompt
// rise is the SPECIFIC prefill evidence (0.40); every other hypothesis gets
// only the shared TTFT (0.20), so the gap is 0.40. Bracket with two margins:
// at a 0.05 margin prefill is DETERMINED; at a 0.50 margin it abstains.
func TestGatePrefillSignature(t *testing.T) {
	deltas := map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95:    {Key: collector.SignalTTFTP95, PctChangeP95: 100, IncidentP95: 2.0, BaselineP95: 1.0, Unit: "seconds"},
		collector.SignalQueueDepth: {Key: collector.SignalQueueDepth, PctChangeMean: 5, IncidentMean: 5, BaselineMean: 4.76, Unit: "requests"},
		collector.SignalAvgPrompt:  {Key: collector.SignalAvgPrompt, PctChangeMean: 80, IncidentMean: 180, BaselineMean: 100, Unit: "tokens"},
	}

	d5 := (&HypothesisEvaluator{AnomalyThreshold: 50, ZScoreThreshold: 2.0, AbstentionMargin: f64(0.05)}).Evaluate(deltas)
	if d5.Status != StatusIncidentDetermined {
		t.Fatalf("prefill leads at a 0.05 margin; want DETERMINED, got %q (cause %q)", d5.Status, d5.LikelyCause)
	}
	if d5.LikelyCause != "Large Prompt Prefill Delay" {
		t.Errorf("expected prefill to lead, got %q", d5.LikelyCause)
	}

	d50 := (&HypothesisEvaluator{AnomalyThreshold: 50, ZScoreThreshold: 2.0, AbstentionMargin: f64(0.50)}).Evaluate(deltas)
	if d50.Status != StatusIncidentUndetermined {
		t.Fatalf("prefill-vs-runner-up gap 0.40 is below the 0.50 margin; want UNDETERMINED, got %q", d50.Status)
	}
}

// TestDiagnosisJSONContract: the Phase 4C.2 fields ride the existing JSON
// output and the status-dependent LikelyCause / reason semantics are stable.
func TestDiagnosisJSONContract(t *testing.T) {
	// Determined: fields present; the reason is empty -> omitted (omitempty).
	diag := gateEvaluator().Evaluate(map[collector.SignalKey]DeltaCompare{
		collector.SignalQueueDepth: {Key: collector.SignalQueueDepth, ZScore: f64(5), PctChangeMean: 200, IncidentMean: 15, BaselineMean: 5, Unit: "requests"},
		collector.SignalTTFTP95:    {Key: collector.SignalTTFTP95, ZScore: f64(4), PctChangeP95: 150, IncidentP95: 2.5, BaselineP95: 1.0, Unit: "seconds"},
	})
	und := gateEvaluator().Evaluate(map[collector.SignalKey]DeltaCompare{
		collector.SignalTTFTP95: {Key: collector.SignalTTFTP95, PctChangeP95: 150, StatSource: "histogram_buckets", Unit: "seconds"},
	})
	none := gateEvaluator().Evaluate(map[collector.SignalKey]DeltaCompare{})

	for name, d := range map[string]Diagnosis{"determined": diag, "undetermined": und, "no_incident": none} {
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatalf("%s: marshal: %v", name, err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: unmarshal: %v", name, err)
		}
		for _, key := range []string{"status", "confidence_score", "detection_signals", "likely_cause"} {
			if _, ok := m[key]; !ok {
				t.Errorf("%s: missing JSON field %q in %s", name, key, b)
			}
		}
		if string(m["detection_signals"]) == "null" {
			t.Errorf("%s: detection_signals must be an array, got null", name)
		}
	}

	if _, ok := mReason(diag); ok {
		t.Errorf("determined verdict should omit the empty reason (omitempty)")
	}
	if _, ok := mReason(und); !ok {
		t.Errorf("undetermined verdict must carry insufficient_evidence_reason")
	}
	undBytes, _ := json.Marshal(und)
	var undMap map[string]json.RawMessage
	_ = json.Unmarshal(undBytes, &undMap)
	if string(undMap["likely_cause"]) != "\"\"" {
		t.Errorf("undetermined likely_cause should marshal to the empty string, got %s", undMap["likely_cause"])
	}
	noneBytes, _ := json.Marshal(none)
	var noneMap map[string]json.RawMessage
	_ = json.Unmarshal(noneBytes, &noneMap)
	if string(noneMap["likely_cause"]) != "\"\"" {
		t.Errorf("no-incident likely_cause should marshal to the empty string (Status is authoritative), got %s", noneMap["likely_cause"])
	}
}

// mReason extracts the (omitempty) insufficient_evidence_reason field, if set.
func mReason(d Diagnosis) (json.RawMessage, bool) {
	b, _ := json.Marshal(d)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	r, ok := m["insufficient_evidence_reason"]
	return r, ok
}

// ---------------------------------------------------------------------
// Investigate integration over httptest Prometheus (histogram + fallback)
// ---------------------------------------------------------------------

// histWindowFixture describes one classic histogram's per-window counter
// advances: cumulative bucket counts by le label, plus _sum and _count
// deltas, each as [baselineDelta, incidentDelta]. The counter starts at 0
// at t=100 and continues monotonically across windows:
// baseline window [100,200], incident window [200,300].
type histWindowFixture struct {
	buckets map[string][2]float64
	sum     [2]float64
	count   [2]float64
}

// windowCounterSeries builds a 2-sample counter series inside the window
// starting at winStart. Baseline windows advance from 0 by d0; incident
// windows continue from the baseline end value and advance by d1.
func windowCounterSeries(labels map[string]string, winStart int64, incident bool, d0, d1 float64) Series {
	first, last := 0.0, d0
	if incident {
		first, last = d0, d0+d1
	}
	return Series{
		Metric: labels,
		Values: [][2]interface{}{
			{float64(winStart), fmt.Sprintf("%g", first)},
			{float64(winStart + 100), fmt.Sprintf("%g", last)},
		},
	}
}

// histInvestigateAPI serves classic histogram series for the TTFT/TPOT
// HistogramBase metrics; every other query returns an empty matrix, so
// unrelated signals are simply absent from the investigation.
func histInvestigateAPI(t *testing.T, ttft, tpot histWindowFixture) *httptest.Server {
	t.Helper()

	type builder func(winStart int64, incident bool) []Series
	builders := map[string]builder{}

	addHist := func(base string, fix histWindowFixture) {
		builders[base+"_bucket"] = func(winStart int64, incident bool) []Series {
			var out []Series
			for le, d := range fix.buckets {
				out = append(out, windowCounterSeries(map[string]string{"le": le}, winStart, incident, d[0], d[1]))
			}
			return out
		}
		builders[base+"_sum"] = func(winStart int64, incident bool) []Series {
			return []Series{windowCounterSeries(map[string]string{}, winStart, incident, fix.sum[0], fix.sum[1])}
		}
		builders[base+"_count"] = func(winStart int64, incident bool) []Series {
			return []Series{windowCounterSeries(map[string]string{}, winStart, incident, fix.count[0], fix.count[1])}
		}
	}
	addHist("vllm:time_to_first_token_seconds", ttft)
	addHist("vllm:request_time_per_output_token_seconds", tpot)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)

		var series []Series
		if b, ok := builders[q]; ok {
			series = b(winStart, winStart >= 200)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	return httptest.NewServer(mux)
}

// TestInvestigateHistogramPathOverHTTP: with classic histograms present in
// Prometheus, Investigate must derive TTFT/TPOT stats from buckets (true
// observation-level quantiles) and tag the evidence provenance accordingly.
func TestInvestigateHistogramPathOverHTTP(t *testing.T) {
	ttft := histWindowFixture{
		buckets: map[string][2]float64{
			"0.1":  {10, 2}, // baseline +10, incident +2
			"0.5":  {30, 4},
			"1.0":  {40, 8},
			"+Inf": {40, 8},
		},
		sum:   [2]float64{12, 12}, // means: 12/40=0.3 -> 12/8=1.5
		count: [2]float64{40, 8},
	}
	tpot := histWindowFixture{
		buckets: map[string][2]float64{"0.05": {40, 8}},
		sum:     [2]float64{1.6, 0.32}, // mean flat at 0.04
		count:   [2]float64{40, 8},
	}
	srv := histInvestigateAPI(t, ttft, tpot)
	defer srv.Close()

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}
	start := time.Unix(200, 0).UTC()
	end := time.Unix(300, 0).UTC()

	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm", StartTime: start, EndTime: end,
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	var ttftDelta, tpotDelta *DeltaCompare
	for i := range res.Deltas {
		switch res.Deltas[i].Key {
		case collector.SignalTTFTP95:
			ttftDelta = &res.Deltas[i]
		case collector.SignalTPOTP95:
			tpotDelta = &res.Deltas[i]
		}
	}
	if ttftDelta == nil || tpotDelta == nil {
		t.Fatalf("expected TTFT and TPOT deltas, got %d deltas", len(res.Deltas))
	}
	// Signals without telemetry (queue depth, GPU, ...) must be skipped, not zero-filled.
	if len(res.Deltas) != 2 {
		t.Errorf("expected exactly 2 deltas, got %d", len(res.Deltas))
	}

	if ttftDelta.StatSource != "histogram_buckets" {
		t.Errorf("TTFT StatSource: want histogram_buckets, got %q", ttftDelta.StatSource)
	}
	// Baseline buckets 10/30/40/40: p50 rank 20 -> 0.3, p95 rank 38 -> 0.9.
	// Incident buckets 2/4/8/8: p50 rank 4 -> 0.5, p95 rank 7.6 -> 0.95.
	for name, want := range map[string]struct{ got, want float64 }{
		"baseline_mean": {ttftDelta.BaselineMean, 0.3},
		"incident_mean": {ttftDelta.IncidentMean, 1.5},
		"baseline_p95":  {ttftDelta.BaselineP95, 0.9},
		"incident_p95":  {ttftDelta.IncidentP95, 0.95},
	} {
		if math.Abs(want.got-want.want) > 1e-9 {
			t.Errorf("TTFT %s: want %v, got %v", name, want.want, want.got)
		}
	}

	// Provenance must be visible on the window stats themselves.
	ws, ok := res.WindowStats[string(collector.SignalTTFTP95)]
	if !ok || len(ws) != 2 {
		t.Fatalf("missing window stats for TTFT")
	}
	if !ws[0].HistogramSource || !ws[1].HistogramSource {
		t.Errorf("expected HistogramSource on both windows, got %v / %v", ws[0].HistogramSource, ws[1].HistogramSource)
	}
	if ws[0].PreAggregated || ws[1].PreAggregated {
		t.Error("histogram-derived stats must not be marked PreAggregated")
	}
	if ws[0].Count != 40 || ws[1].Count != 8 {
		t.Errorf("observation counts: want 40/8, got %d/%d", ws[0].Count, ws[1].Count)
	}

	if tpotDelta.StatSource != "histogram_buckets" {
		t.Errorf("TPOT StatSource: want histogram_buckets, got %q", tpotDelta.StatSource)
	}
	if math.Abs(tpotDelta.BaselineP95-0.0475) > 1e-9 || math.Abs(tpotDelta.IncidentP95-0.0475) > 1e-9 {
		t.Errorf("TPOT p95 flat at 0.0475, got %v / %v", tpotDelta.BaselineP95, tpotDelta.IncidentP95)
	}
}

// modelAmbiguityAPI serves /api/v1/query (used by DiscoverModels) listing
// distinct `model_name` series; no range data is needed because the guard
// fires before collection.
func modelAmbiguityAPI(t *testing.T, models []string) *httptest.Server {
	t.Helper()
	var vec []Series
	for _, m := range models {
		vec = append(vec, Series{Metric: map[string]string{"model_name": m, "engine": "0"}})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "vector",
				"result":     vec,
			},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// TestInvestigateNoSelectedModelMultipleAvailable: when no model selector is
// configured and the deployment serves multiple models, Investigate must
// refuse with an actionable ErrModelAmbiguity (listing the models) rather
// than averaging unrelated models together.
func TestInvestigateNoSelectedModelMultipleAvailable(t *testing.T) {
	srv := modelAmbiguityAPI(t, []string{"llama-3-70b", "mistral-8x7b"})
	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}

	_, err = inv.Investigate(context.Background(), Request{
		ServiceName: "vllm",
		StartTime:   time.Unix(200, 0).UTC(),
		EndTime:     time.Unix(300, 0).UTC(),
	})
	amb, ok := err.(*ErrModelAmbiguity)
	if !ok {
		t.Fatalf("expected *ErrModelAmbiguity, got %v", err)
	}
	if len(amb.Models) != 2 || amb.Models[0] != "llama-3-70b" || amb.Models[1] != "mistral-8x7b" {
		t.Fatalf("expected both discovered models listed, got %v", amb.Models)
	}
	if !strings.Contains(amb.Error(), "llama-3-70b") || !strings.Contains(amb.Error(), "VLLM_MODEL") {
		t.Errorf("ambiguity message should be actionable; got %q", amb.Error())
	}
}

// TestInvestigateSelectedModelProceeds: with a selector configured, the
// guard is bypassed and collection proceeds even on a multi-model backend.
func TestInvestigateSelectedModelProceeds(t *testing.T) {
	srv := modelAmbiguityAPI(t, []string{"llama-3-70b", "mistral-8x7b"})
	c := collector.NewPromClient(srv.URL)
	c.SetModelSelector("llama-3-70b")
	inv, err := NewInvestigator(c, testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}

	// No range data is served, so the investigation should reach the
	// "no incident-window telemetry available" error — proving the model
	// guard did NOT fire (it would have returned ErrModelAmbiguity instead).
	_, err = inv.Investigate(context.Background(), Request{
		ServiceName: "vllm",
		StartTime:   time.Unix(200, 0).UTC(),
		EndTime:     time.Unix(300, 0).UTC(),
	})
	if err == nil {
		t.Fatal("expected an error (no telemetry), got nil")
	}
	if _, isAmb := err.(*ErrModelAmbiguity); isAmb {
		t.Fatalf("selector should bypass the ambiguity guard, got %v", err)
	}
}

// TestInvestigateHistogramFallbackOverHTTP: when the histogram queries come
// back empty, Investigate must fall back to the pre-aggregated P95 gauges and
// tag the evidence as pre_aggregated_gauge (not fabricate histogram stats).
func TestInvestigateHistogramFallbackOverHTTP(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)
		incident := winStart >= 200

		gaugeSeries := func(vals ...float64) []Series {
			pairs := make([][2]interface{}, 0, len(vals))
			for i, v := range vals {
				pairs = append(pairs, [2]interface{}{
					float64(winStart) + float64(i)*50, fmt.Sprintf("%g", v),
				})
			}
			return []Series{{Metric: map[string]string{}, Values: pairs}}
		}

		var series []Series
		switch q {
		case "vllm:time_to_first_token_seconds_p95":
			if incident {
				series = gaugeSeries(1.2, 2.0, 2.8) // mean 2.0, p95 2.72
			} else {
				// Half-open baseline [t_inject-100s, t_inject): samples at
				// t=100, 150 qualify; the t=200 sample sits exactly at
				// t_inject and belongs to the incident window, so baseline
				// p95 is over {0.8, 1.0} = 0.99.
				series = gaugeSeries(0.8, 1.0, 1.2) // p95 over [100,200): 0.99
			}
		case "vllm:request_time_per_output_token_seconds_p95":
			series = gaugeSeries(0.04, 0.04, 0.04)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}
	start := time.Unix(200, 0).UTC()
	end := time.Unix(300, 0).UTC()

	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm", StartTime: start, EndTime: end,
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	var ttftDelta *DeltaCompare
	for i := range res.Deltas {
		if res.Deltas[i].Key == collector.SignalTTFTP95 {
			ttftDelta = &res.Deltas[i]
		}
	}
	if ttftDelta == nil {
		t.Fatal("expected TTFT delta via gauge fallback")
	}
	if ttftDelta.StatSource != "pre_aggregated_gauge" {
		t.Errorf("StatSource: want pre_aggregated_gauge, got %q", ttftDelta.StatSource)
	}
	// Baseline is a half-open window [100s, 200s): only the t=100 and t=150
	// samples ({0.8, 1.0}) qualify; the t=200 sample sits exactly at
	// t_inject and belongs to the incident window. p95({0.8,1.0}) = 0.99.
	if math.Abs(ttftDelta.BaselineP95-0.99) > 1e-9 {
		t.Errorf("baseline p95: want 0.99, got %v", ttftDelta.BaselineP95)
	}
	if math.Abs(ttftDelta.IncidentP95-2.72) > 1e-9 {
		t.Errorf("incident p95: want 2.72, got %v", ttftDelta.IncidentP95)
	}

	ws, ok := res.WindowStats[string(collector.SignalTTFTP95)]
	if !ok || len(ws) != 2 {
		t.Fatal("missing window stats for TTFT")
	}
	if ws[0].HistogramSource || ws[1].HistogramSource {
		t.Error("fallback stats must not claim HistogramSource")
	}
	if !ws[0].PreAggregated || !ws[1].PreAggregated {
		t.Error("fallback stats should be marked PreAggregated")
	}
}

// TestInvestigatePairedFallback: baseline has histogram data, incident does
// not. Investigate must fall back to gauges for BOTH windows.
func TestInvestigatePairedFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)
		incident := winStart >= 200

		var series []Series
		switch {
		case q == "vllm:time_to_first_token_seconds_bucket":
			if !incident {
				// Histogram buckets ONLY for baseline
				series = []Series{
					windowCounterSeries(map[string]string{"le": "0.1"}, winStart, false, 10, 0),
					windowCounterSeries(map[string]string{"le": "+Inf"}, winStart, false, 40, 0),
				}
			}
		case q == "vllm:time_to_first_token_seconds_count":
			if !incident {
				series = []Series{windowCounterSeries(map[string]string{}, winStart, false, 40, 0)}
			}
		case q == "vllm:time_to_first_token_seconds_p95":
			// Gauge fallback provided for BOTH
			if incident {
				series = []Series{windowCounterSeries(map[string]string{}, winStart, true, 2.0, 0)}
			} else {
				series = []Series{windowCounterSeries(map[string]string{}, winStart, false, 1.0, 0)}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}
	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm",
		StartTime:   time.Unix(200, 0).UTC(),
		EndTime:     time.Unix(300, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	var ttftDelta *DeltaCompare
	for i := range res.Deltas {
		if res.Deltas[i].Key == collector.SignalTTFTP95 {
			ttftDelta = &res.Deltas[i]
		}
	}
	if ttftDelta == nil {
		t.Fatal("expected TTFT delta")
	}

	// Must be pre_aggregated_gauge because incident histogram failed
	if ttftDelta.StatSource != "pre_aggregated_gauge" {
		t.Errorf("StatSource: want pre_aggregated_gauge, got %q", ttftDelta.StatSource)
	}

	ws := res.WindowStats[string(collector.SignalTTFTP95)]
	if ws[0].HistogramSource || ws[1].HistogramSource {
		t.Errorf("HistogramSource should be false for both due to paired fallback, got %v/%v",
			ws[0].HistogramSource, ws[1].HistogramSource)
	}
}

// TestInvestigateSimulatedWorkloadSignalsEndToEnd: the two workload signals
// (simulated:avg_prompt_tokens, simulated:request_arrival_rate_rps) must flow
// through the REAL collector-to-evaluator path — catalogue lookup, PromQL
// query, gauge aggregation, delta construction — without any manual delta
// injection. The fixture serves:
//
//   - TTFT P95 gauges (baseline mean 1.0 / incident mean 2.0, +100%) to
//     clear the detection gate;
//   - avg_prompt_tokens 100 -> 180 (+80%) — the only hypothesis-specific
//     evidence present;
//   - request_arrival_rate_rps flat (5 in both windows, 0%) — observed
//     neutral; must produce no evidence for or against any hypothesis.
//
// Expected outcome: prefill = 0.20 (shared TTFT) + 0.40 (specific avgPrompt)
// = 0.60; queue/config/KV each 0.20 (shared TTFT only). Gap 0.40 >= 0.10
// -> INCIDENT_DETERMINED "Large Prompt Prefill Delay".
func TestInvestigateSimulatedWorkloadSignalsEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)
		incident := winStart >= 200

		// Gauge series: samples land on the same window-relative offset in
		// baseline and incident windows, so window statistics are comparable.
		// (processGaugeSeries only reads float64 timestamps and string values.)
		gauge := func(vals ...float64) []Series {
			pairs := make([][2]interface{}, 0, len(vals))
			for i, v := range vals {
				pairs = append(pairs, [2]interface{}{float64(winStart) + float64(i)*50, fmt.Sprintf("%g", v)})
			}
			return []Series{{Metric: map[string]string{}, Values: pairs}}
		}

		var series []Series
		switch q {
		case "vllm:time_to_first_token_seconds_p95":
			if incident {
				series = gauge(2.0)
			} else {
				series = gauge(1.0)
			}
		case "simulated:avg_prompt_tokens":
			if incident {
				series = gauge(180)
			} else {
				series = gauge(100)
			}
		case "simulated:request_arrival_rate_rps":
			series = gauge(5) // flat in both windows
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	}))
	defer srv.Close()

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}
	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm",
		StartTime:   time.Unix(200, 0).UTC(),
		EndTime:     time.Unix(300, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	var avgDelta, arrivalDelta *DeltaCompare
	for i := range res.Deltas {
		switch res.Deltas[i].Key {
		case collector.SignalAvgPrompt:
			avgDelta = &res.Deltas[i]
		case collector.SignalArrivalRate:
			arrivalDelta = &res.Deltas[i]
		}
	}
	if avgDelta == nil {
		t.Fatalf("avg_prompt_tokens did not reach the evaluator via the collection path; deltas: %+v", res.Deltas)
	}
	if arrivalDelta == nil {
		t.Fatalf("request_arrival_rate_rps did not reach the evaluator via the collection path; deltas: %+v", res.Deltas)
	}
	// Units must come from the signal catalogue, not be invented.
	if avgDelta.Unit != "tokens" {
		t.Errorf("avg_prompt_tokens unit: want \"tokens\", got %q", avgDelta.Unit)
	}
	if arrivalDelta.Unit != "requests/second" {
		t.Errorf("arrival rate unit: want \"requests/second\", got %q", arrivalDelta.Unit)
	}
	if avgDelta.BaselineMean != 100 || avgDelta.IncidentMean != 180 {
		t.Errorf("avg_prompt_tokens means: want 100/180, got %v/%v", avgDelta.BaselineMean, avgDelta.IncidentMean)
	}
	if avgDelta.PctChangeMean != 80 {
		t.Errorf("avg_prompt_tokens %% change: want +80, got %v", avgDelta.PctChangeMean)
	}
	if arrivalDelta.PctChangeMean != 0 {
		t.Errorf("arrival rate %% change: want 0 (flat), got %v", arrivalDelta.PctChangeMean)
	}

	// The gate now sees the new signals: avgPrompt +80% > 50% is clear.
	gateClear := false
	for _, s := range res.Diagnosis.DetectionSignals {
		if strings.Contains(s, "clear") && strings.Contains(s, "Average Prompt Tokens") {
			gateClear = true
		}
	}
	if !gateClear {
		t.Errorf("gate notes should include a clear avg-prompt signal, got %v", res.Diagnosis.DetectionSignals)
	}
	if res.Diagnosis.Status != StatusIncidentDetermined {
		t.Fatalf("status: want INCIDENT_DETERMINED, got %q (reason: %s)", res.Diagnosis.Status, res.Diagnosis.InsufficientEvidenceReason)
	}
	if res.Diagnosis.LikelyCause != "Large Prompt Prefill Delay" {
		t.Fatalf("likely cause: want Large Prompt Prefill Delay, got %q", res.Diagnosis.LikelyCause)
	}
	// 0.20 + 0.40 is not exactly representable in IEEE-754, so compare with a
	// small tolerance rather than strict equality.
	if math.Abs(res.Diagnosis.ConfidenceScore-0.60) > 1e-9 {
		t.Errorf("confidence score: want 0.60 (0.20 shared TTFT + 0.40 specific avgPrompt), got %v", res.Diagnosis.ConfidenceScore)
	}

	// The specific evidence must be present and classified; the shared TTFT
	// finding must remain shared.
	var specific, shared bool
	for _, f := range res.Diagnosis.Findings {
		if f.MetricName == "avg_prompt_tokens" && f.Relevance == Supports && f.Category == CategorySpecific {
			specific = true
		}
		if f.MetricName == "vllm:time_to_first_token_seconds" && f.Relevance == Supports && f.Category == CategoryShared {
			shared = true
		}
	}
	if !specific {
		t.Errorf("expected a SPECIFIC Supports finding on avg_prompt_tokens, got %+v", res.Diagnosis.Findings)
	}
	if !shared {
		t.Errorf("expected the SHARED TTFT finding to remain, got %+v", res.Diagnosis.Findings)
	}
	// A flat arrival rate must not surface as any kind of evidence.
	for _, f := range res.Diagnosis.Findings {
		if f.MetricName == "request_arrival_rate_rps" {
			t.Errorf("flat arrival rate must produce no finding, got %+v", f)
		}
	}
}

// TestInvestigateAbsentSimulatedSignalsNoFabrication: when the two simulated
// workload queries return empty matrices (metric unavailable), no deltas for
// those keys may be fabricated — absent telemetry stays absent, and the
// investigation proceeds on the telemetry that exists (TTFT only). With just
// the shared TTFT rise, all four hypotheses land on the same 0.20 shared
// score, the gap is 0 < 0.10, and the verdict must be UNDETERMINED — a
// shared-only rise cannot name a root cause.
func TestInvestigateAbsentSimulatedSignalsNoFabrication(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)
		incident := winStart >= 200

		var series []Series
		switch q {
		case "vllm:time_to_first_token_seconds_p95":
			if incident {
				series = []Series{{Metric: map[string]string{}, Values: [][2]interface{}{{float64(winStart), "2.0"}}}}
			} else {
				series = []Series{{Metric: map[string]string{}, Values: [][2]interface{}{{float64(winStart), "1.0"}}}}
			}
			// simulated:avg_prompt_tokens and
			// simulated:request_arrival_rate_rps intentionally return empty:
			// the signals stay absent, not zero-filled.
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	}))
	defer srv.Close()

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}
	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm",
		StartTime:   time.Unix(200, 0).UTC(),
		EndTime:     time.Unix(300, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}
	for _, d := range res.Deltas {
		if d.Key == collector.SignalAvgPrompt {
			t.Errorf("avg_prompt_tokens delta fabricated for an absent query: %+v", d)
		}
		if d.Key == collector.SignalArrivalRate {
			t.Errorf("arrival-rate delta fabricated for an absent query: %+v", d)
		}
	}
	if len(res.Deltas) != 1 {
		t.Fatalf("expected exactly 1 delta (TTFT), got %d: %+v", len(res.Deltas), res.Deltas)
	}
	if res.Diagnosis.Status != StatusIncidentUndetermined {
		t.Errorf("with shared-only evidence and the 0.10 abstention margin, want INCIDENT_UNDETERMINED, got %q", res.Diagnosis.Status)
	}
}

func TestDeltaCompareJSONNullZScore(t *testing.T) {
	cmp := DeltaCompare{
		Key:          collector.SignalTTFTP95,
		Friendly:     "TTFT P95",
		Unit:         "seconds",
		BaselineMean: 1.0,
		IncidentMean: 2.0,
		ZScore:       nil,
	}
	b, err := json.Marshal(cmp)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var mapOut map[string]interface{}
	if err := json.Unmarshal(b, &mapOut); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	val, exists := mapOut["z_score"]
	if !exists {
		t.Fatal("expected z_score field in JSON output")
	}
	if val != nil {
		t.Errorf("expected z_score to be null, got %v", val)
	}
}

func TestInvestigatePairedFallbackInvalidSum(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)
		incident := winStart >= 200

		var series []Series
		switch {
		case q == "vllm:time_to_first_token_seconds_bucket":
			// Buckets present for BOTH windows
			series = []Series{
				windowCounterSeries(map[string]string{"le": "0.1"}, winStart, incident, 10, 5),
				windowCounterSeries(map[string]string{"le": "+Inf"}, winStart, incident, 40, 10),
			}
		case q == "vllm:time_to_first_token_seconds_count":
			// Count present for BOTH windows
			series = []Series{windowCounterSeries(map[string]string{}, winStart, incident, 40, 10)}
		case q == "vllm:time_to_first_token_seconds_sum":
			// Sum present ONLY for baseline window; incident sum missing/empty!
			if !incident {
				series = []Series{windowCounterSeries(map[string]string{}, winStart, false, 20, 5)}
			}
		case q == "vllm:time_to_first_token_seconds_p95":
			// Gauge fallback provided for BOTH
			if incident {
				series = []Series{windowCounterSeries(map[string]string{}, winStart, true, 2.0, 0)}
			} else {
				series = []Series{windowCounterSeries(map[string]string{}, winStart, false, 1.0, 0)}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), testTelemetryOpts())
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}
	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm",
		StartTime:   time.Unix(200, 0).UTC(),
		EndTime:     time.Unix(300, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	var ttftDelta *DeltaCompare
	for i := range res.Deltas {
		if res.Deltas[i].Key == collector.SignalTTFTP95 {
			ttftDelta = &res.Deltas[i]
		}
	}
	if ttftDelta == nil {
		t.Fatal("expected TTFT delta")
	}

	// Must trigger paired fallback -> pre_aggregated_gauge for BOTH windows
	if ttftDelta.StatSource != "pre_aggregated_gauge" {
		t.Errorf("StatSource: want pre_aggregated_gauge, got %q", ttftDelta.StatSource)
	}

	ws := res.WindowStats[string(collector.SignalTTFTP95)]
	if ws[0].HistogramSource || ws[1].HistogramSource {
		t.Errorf("HistogramSource should be false for both due to paired fallback, got %v/%v",
			ws[0].HistogramSource, ws[1].HistogramSource)
	}
}

// ---------------------------------------------------------------------
// Task 2: Full mandatory-set integration tests
// ---------------------------------------------------------------------

// TestInvestigateMandatoryKeyMissingK2FreshnessTimeout exercises the freshness-timeout
// path: one mandatory key (KVCacheUsage) provides only a single qualifying timestamp
// across both windows, so the K=2 barrier cannot be satisfied and Evaluate() must
// NOT be called. The result carries InsufficientEvidenceReason="freshness_timeout",
// an empty status, empty Deltas, and a TelemetryErrorFreshnessTimeout entry.
func TestInvestigateMandatoryKeyMissingK2FreshnessTimeout(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
		winStart := int64(startF)

		gaugeSeries := func(vals ...float64) []collector.Series {
			pairs := make([][2]interface{}, len(vals))
			for i, v := range vals {
				pairs[i] = [2]interface{}{float64(winStart) + float64(i)*50, fmt.Sprintf("%g", v)}
			}
			return []collector.Series{{Metric: map[string]string{}, Values: pairs}}
		}

		var series []collector.Series
		switch q {
		case "vllm:time_to_first_token_seconds_p95":
			series = gaugeSeries(1.0, 1.2, 2.0) // OK
		case "vllm:request_time_per_output_token_seconds_p95":
			series = gaugeSeries(0.04, 0.05, 0.05) // OK
		case "vllm:num_requests_waiting":
			series = gaugeSeries(10.0, 15.0, 20.0) // OK
		case "vllm:num_requests_running":
			series = gaugeSeries(5.0, 6.0, 7.0) // OK
		case "vllm:kv_cache_usage_perc":
			// Only ONE qualifying sample per window → K=2 NOT satisfied for this mandatory key!
			if winStart >= 200 {
				series = gaugeSeries(55.0) // single sample in incident
			} else {
				series = gaugeSeries(40.0) // single sample in baseline
			}
		case "vllm:request_success_total":
			series = gaugeSeries(100.0, 110.0, 120.0) // OK
		default:
			// Any other query (e.g. histograms) → no data
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Construct telemetry options with ALL six mandatory keys.
	opts := collector.TelemetryOptions{
		MandatoryKeys: []collector.SignalKey{
			collector.SignalTTFTP95, collector.SignalTPOTP95,
			collector.SignalQueueDepth, collector.SignalRunningReqs,
			collector.SignalKVCacheUsage, collector.SignalCompletedReqs,
		},
		OptionalKeys:          nil,
		Keys:                  nil, // nil Keys → Investigate uses defaults below
		InvestigationDuration: 100 * time.Second,
		BaselineDuration:      100 * time.Second,
		ScrapeInterval:        50 * time.Second,
	}

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), opts)
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}

	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm", StartTime: time.Unix(200, 0).UTC(), EndTime: time.Unix(300, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	// Freshness timeout → no deltas produced.
	if len(res.Deltas) != 0 {
		t.Errorf("expected 0 deltas on freshness timeout, got %d", len(res.Deltas))
	}

	// Diagnosis.Status should be empty (not NO_INCIDENT, not INCIDENT_DETERMINED).
	if res.Diagnosis.Status != "" {
		t.Errorf("Diagnosis.Status on freshness timeout: want empty, got %q", res.Diagnosis.Status)
	}

	// Diagnosis.InsufficientEvidenceReason must indicate freshness timeout.
	if res.Diagnosis.InsufficientEvidenceReason != "freshness_timeout" {
		t.Errorf("InsufficientEvidenceReason: want freshness_timeout, got %q", res.Diagnosis.InsufficientEvidenceReason)
	}

	// TelemetryErrors must contain a freshness timeout entry.
	var foundTimeout bool
	for _, te := range res.TelemetryErrors {
		if te.Kind == collector.TelemetryErrorFreshnessTimeout {
			foundTimeout = true
			break
		}
	}
	if !foundTimeout {
		t.Error("TelemetryErrors missing TelemetryErrorFreshnessTimeout")
	}

	// WindowStats should still be built from whatever partial data we had.
	if res.WindowStats == nil {
		t.Fatal("WindowStats should not be nil even on freshness timeout")
	}
}

// TestInvestigateAllMandatoryKeysPassNormalDiagnosis verifies the happy path when
// all six mandatory keys provide ≥2 qualifying timestamps each, the freshness
// barrier completes, and evaluation reaches a final diagnosis status.
func TestInvestigateAllMandatoryKeysPassNormalDiagnosis(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		startF, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)

		gaugeSeries := func(vals ...float64) []collector.Series {
			pairs := make([][2]interface{}, len(vals))
			for i, v := range vals {
				pairs[i] = [2]interface{}{startF + float64(i)*25, fmt.Sprintf("%g", v)}
			}
			return []collector.Series{{Metric: map[string]string{}, Values: pairs}}
		}

		var series []collector.Series
		switch q {
		case "vllm:time_to_first_token_seconds_p95":
			series = gaugeSeries(1.0, 1.5, 2.0, 2.5) // 4 samples at {100,125,150,175|200,225,250,275}
		case "vllm:request_time_per_output_token_seconds_p95":
			series = gaugeSeries(0.04, 0.05, 0.05, 0.06)
		case "vllm:num_requests_waiting":
			series = gaugeSeries(10.0, 15.0, 20.0, 25.0)
		case "vllm:num_requests_running":
			series = gaugeSeries(5.0, 6.0, 7.0, 8.0)
		case "vllm:kv_cache_usage_perc":
			series = gaugeSeries(40.0, 50.0, 55.0, 60.0)
		case "vllm:request_success_total":
			series = gaugeSeries(100.0, 110.0, 120.0, 130.0)
		default:
			// No data for unknown queries (e.g. histogram queries)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := collector.TelemetryOptions{
		MandatoryKeys: []collector.SignalKey{
			collector.SignalTTFTP95, collector.SignalTPOTP95,
			collector.SignalQueueDepth, collector.SignalRunningReqs,
			collector.SignalKVCacheUsage, collector.SignalCompletedReqs,
		},
		OptionalKeys:          nil,
		Keys:                  nil,
		InvestigationDuration: 100 * time.Second,
		BaselineDuration:      100 * time.Second,
		ScrapeInterval:        50 * time.Second,
	}

	inv, err := NewInvestigator(collector.NewPromClient(srv.URL), testGate(), opts)
	if err != nil {
		t.Fatalf("NewInvestigator: %v", err)
	}

	res, err := inv.Investigate(context.Background(), Request{
		ServiceName: "vllm", StartTime: time.Unix(200, 0).UTC(), EndTime: time.Unix(300, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("Investigate: %v", err)
	}

	// All mandatory keys satisfied → deltas produced.
	if len(res.Deltas) == 0 {
		t.Fatal("expected non-empty deltas when barrier succeeds")
	}

	// Evaluation must have run → Diagnosis.Status must be one of the defined diagnosis statuses.
	switch res.Diagnosis.Status {
	case "NO_INCIDENT", "INCIDENT_DETERMINED", "INCIDENT_UNDETERMINED":
		// OK — valid diagnosis statuses
	default:
		t.Errorf("unexpected Diagnosis.Status: %q", res.Diagnosis.Status)
	}

	// Diagnosis.InsufficientEvidenceReason must be empty when evaluation completed.
	if res.Diagnosis.InsufficientEvidenceReason != "" {
		t.Errorf("expected empty InsufficientEvidenceReason, got %q", res.Diagnosis.InsufficientEvidenceReason)
	}

	// TelemetryErrors should NOT contain freshness timeout.
	for _, te := range res.TelemetryErrors {
		if te.Kind == collector.TelemetryErrorFreshnessTimeout {
			t.Error("TelemetryErrors must not contain freshness timeout when barrier succeeded")
		}
	}

	// Verify window stats present for at least one key.
	if len(res.WindowStats) == 0 {
		t.Error("WindowStats should be populated after barrier success")
	}

	// All 6 expected mandatory-key deltas should be present.
	expectedKeys := []collector.SignalKey{
		collector.SignalTTFTP95, collector.SignalTPOTP95,
		collector.SignalQueueDepth, collector.SignalRunningReqs,
		collector.SignalKVCacheUsage, collector.SignalCompletedReqs,
	}
	for _, ek := range expectedKeys {
		found := false
		for i := range res.Deltas {
			if res.Deltas[i].Key == ek {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing delta for mandatory key %s", ek)
		}
	}
}
