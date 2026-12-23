package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// promAPI builds an httptest server that answers /api/v1/query_range with the
// given series (mirrors the real Prometheus HTTP API v1 range-query shape).
func promAPI(t *testing.T, series []Series) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	return httptest.NewServer(mux)
}

// sample builds a [ts, "value"] pair as Prometheus returns them.
func sample(ts float64, val float64) [2]interface{} {
	return [2]interface{}{ts, fmt.Sprintf("%g", val)}
}

// ---------------------------------------------------------------------
// Counter aggregation tests
// ---------------------------------------------------------------------

// TestCounterDeltasSummedAcrossSeries: two pods each advancing their own
// counter; the per-step deltas must SUM (10+5=15), not average (7.5).
func TestCounterDeltasSummedAcrossSeries(t *testing.T) {
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 1000), sample(105, 1010), sample(110, 1030),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 2000), sample(105, 2005), sample(110, 2015),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 delta observations, got %d: %+v", len(got), got)
	}
	// t=105: pod1 delta 10, pod2 delta 5 -> sum 15 (average would be 7.5)
	if got[0].Value != 15 {
		t.Errorf("t=105: expected summed delta 15, got %v", got[0].Value)
	}
	// t=110: pod1 delta 20, pod2 delta 10 -> sum 30
	if got[1].Value != 30 {
		t.Errorf("t=110: expected summed delta 30, got %v", got[1].Value)
	}
	if got[0].Timestamp.Unix() != 105 || got[1].Timestamp.Unix() != 110 {
		t.Errorf("timestamps misaligned: %+v", got)
	}
}

// TestCounterResetHandledIndependently: pod-2 restarts mid-window (its counter
// drops). Pod-1 must be unaffected; pod-2's post-reset advance must count.
func TestCounterResetHandledIndependently(t *testing.T) {
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 1000), sample(105, 1010), sample(110, 1020),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 500), sample(105, 3), sample(110, 8), // reset at t=105
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d", len(got))
	}
	// t=105: pod1 +10; pod2 reset (500 -> 3): delta = 3 (value since reset).
	if got[0].Value != 13 {
		t.Errorf("t=105: expected 10+3=13 after reset, got %v", got[0].Value)
	}
	// t=110: pod1 +10; pod2 +5 -> 15
	if got[1].Value != 15 {
		t.Errorf("t=110: expected 10+5=15, got %v", got[1].Value)
	}
}

// TestCounterResetIndependenceAcrossPods: a reset on one pod must not drag the
// other pod's contribution negative or clamp it to zero.
func TestCounterResetIndependenceAcrossPods(t *testing.T) {
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(105, 200),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 900), sample(105, 0), // full reset to exactly 0
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 1 {
		t.Fatalf("expected 1 observation, got %d", len(got))
	}
	// pod1 delta 100; pod2 reset to 0 -> delta 0. Sum must be 100 (not 100-900 clamped, not averaged).
	if got[0].Value != 100 {
		t.Errorf("expected 100, got %v", got[0].Value)
	}
}

// TestNewlyAppearingSeriesNoLifetimeSpike: a series that first appears
// mid-window with a large accumulated lifetime value must NOT contribute that
// value as a delta at its first sample.
func TestNewlyAppearingSeriesNoLifetimeSpike(t *testing.T) {
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(105, 110), sample(110, 120),
		}},
		{Metric: map[string]string{"instance": "pod-new"}, Values: [][2]interface{}{
			// appears at t=105 carrying a lifetime counter of 50,000
			sample(105, 50000), sample(110, 50010),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=105: pod1 +10; pod-new first sample -> contributes 0 (not 50000!)
	if got[0].Value != 10 {
		t.Errorf("t=105: expected 10 (new series lifetime value suppressed), got %v", got[0].Value)
	}
	// t=110: pod1 +10; pod-new +10 -> 20
	if got[1].Value != 20 {
		t.Errorf("t=110: expected 20, got %v", got[1].Value)
	}
}

// TestMissingSamplesTimestampAlignment: series with different lengths and a
// gap in the middle; deltas must align on exact timestamps and skip gaps
// (a delta across a gap uses the previous available sample).
func TestMissingSamplesTimestampAlignment(t *testing.T) {
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(105, 110), sample(110, 120), sample(115, 130),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			// pod-2 missing the t=110 scrape entirely
			sample(100, 200), sample(105, 210), sample(115, 230),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 3 {
		t.Fatalf("expected 3 observations (105, 110, 115), got %d: %+v", len(got), got)
	}
	byTs := map[int64]float64{}
	for _, o := range got {
		byTs[o.Timestamp.Unix()] = o.Value
	}
	// t=105: pod1 +10, pod2 +10 -> 20
	if byTs[105] != 20 {
		t.Errorf("t=105: expected 20, got %v", byTs[105])
	}
	// t=110: only pod1 present -> +10 (its own consecutive delta)
	if byTs[110] != 10 {
		t.Errorf("t=110: expected 10 (pod1 only), got %v", byTs[110])
	}
	// t=115: pod1 +10, pod2 230-210=+20 -> 30
	if byTs[115] != 30 {
		t.Errorf("t=115: expected 30, got %v", byTs[115])
	}
}

// TestGaugeAggregationAverages: gauge signals average across series at each
// timestamp (existing intended behaviour, now explicit).
func TestGaugeAggregationAverages(t *testing.T) {
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 10), sample(105, 20),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 30), sample(105, 40),
		}},
	}

	got := processGaugeSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d", len(got))
	}
	if got[0].Value != 20 { // (10+30)/2
		t.Errorf("t=100: expected avg 20, got %v", got[0].Value)
	}
	if got[1].Value != 30 { // (20+40)/2
		t.Errorf("t=105: expected avg 30, got %v", got[1].Value)
	}
}

// TestCollectWindowCounterEndToEnd: full CollectWindow over an httptest
// Prometheus — the counter path must produce summed per-step deltas.
func TestCollectWindowCounterEndToEnd(t *testing.T) {
	srv := promAPI(t, []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 1000), sample(105, 1010),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 2000), sample(105, 2015),
		}},
	})
	defer srv.Close()

	c := NewPromClient(srv.URL)
	out, err := c.CollectWindow(context.Background(), []SignalKey{SignalCompletedReqs},
		time.Unix(100, 0), time.Unix(105, 0), 5*time.Second)
	if err != nil {
		t.Fatalf("CollectWindow: %v", err)
	}
	ss, ok := out[SignalCompletedReqs]
	if !ok {
		t.Fatal("expected completed-requests series in output")
	}
	if len(ss.Observations) != 1 || ss.Observations[0].Value != 25 {
		t.Fatalf("expected single summed delta of 25, got %+v", ss.Observations)
	}
}

// TestCollectWindowGaugeEndToEnd: gauge path through CollectWindow averages.
func TestCollectWindowGaugeEndToEnd(t *testing.T) {
	srv := promAPI(t, []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 4), sample(105, 6),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 8), sample(105, 10),
		}},
	})
	defer srv.Close()

	c := NewPromClient(srv.URL)
	out, err := c.CollectWindow(context.Background(), []SignalKey{SignalQueueDepth},
		time.Unix(100, 0), time.Unix(105, 0), 5*time.Second)
	if err != nil {
		t.Fatalf("CollectWindow: %v", err)
	}
	ss := out[SignalQueueDepth]
	if len(ss.Observations) != 2 || ss.Observations[0].Value != 6 || ss.Observations[1].Value != 8 {
		t.Fatalf("expected averaged gauge observations [6 8], got %+v", ss.Observations)
	}
}

// TestSignalCatalogueWorkloadSignals: the two workload-characteristic signals
// must be registered with their exact simulator PromQL names, their
// documented units, and the correct aggregation flags (plain gauges: no
// counter handling, not pre-aggregated, no histogram base).
func TestSignalCatalogueWorkloadSignals(t *testing.T) {
	cases := []struct {
		key  SignalKey
		prom string
		unit string
	}{
		{SignalAvgPrompt, `simulated:avg_prompt_tokens`, "tokens"},
		{SignalArrivalRate, `simulated:request_arrival_rate_rps`, "requests/second"},
	}
	for _, c := range cases {
		sig, ok := GetSignal(c.key)
		if !ok {
			t.Fatalf("catalogue missing %v", c.key)
		}
		if sig.PromQL != c.prom {
			t.Errorf("%v PromQL: want %q, got %q", c.key, c.prom, sig.PromQL)
		}
		if sig.Unit != c.unit {
			t.Errorf("%v unit: want %q, got %q", c.key, c.unit, sig.Unit)
		}
		if sig.Counter {
			t.Errorf("%v must not be marked Counter", c.key)
		}
		if sig.PreAggregated {
			t.Errorf("%v must not be marked PreAggregated", c.key)
		}
		if sig.HistogramBase != "" {
			t.Errorf("%v must not declare a HistogramBase, got %q", c.key, sig.HistogramBase)
		}
	}
}

// ---------------------------------------------------------------------
// Duplicate timestamp handling tests (Phase 4D.3 fix)
// ---------------------------------------------------------------------

// TestCounterSeriesDuplicateTimestampIgnored: when a counter series has
// duplicate timestamps, the second occurrence is ignored to prevent
// double-counting deltas.
func TestCounterSeriesDuplicateTimestampIgnored(t *testing.T) {
	// pod-1 has duplicate at t=105
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(105, 110), sample(105, 120), sample(110, 125),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=105: first occurrence uses delta 10 (110-100)
	// t=110: delta 15 (125-110, using prevVal from last accepted t=105)
	if got[0].Value != 10 {
		t.Errorf("t=105: expected delta 10, got %v", got[0].Value)
	}
	if got[1].Value != 15 {
		t.Errorf("t=110: expected delta 15, got %v", got[1].Value)
	}
}

// TestCounterSeriesDuplicateTimestampDifferentSeries: each series tracks
// its own timestamps independently. Duplicates within one series should
// not affect other series.
func TestCounterSeriesDuplicateTimestampDifferentSeries(t *testing.T) {
	// pod-1 has duplicate at t=105, pod-2 does not
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(105, 110), sample(105, 115), sample(110, 120),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 200), sample(105, 210), sample(110, 220),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=105: pod1 delta 10 (using first occurrence 110, skips duplicate 115),
	// pod2 delta 10 -> sum 20
	// t=110: pod1 delta 10 (from 120), pod2 delta 10 -> sum 20
	if got[0].Value != 20 {
		t.Errorf("t=105: expected summed delta 20, got %v", got[0].Value)
	}
	if got[1].Value != 20 {
		t.Errorf("t=110: expected summed delta 20, got %v", got[1].Value)
	}
}

// TestGaugeSeriesDuplicateTimestampIgnored: gauge processing ignores
// duplicate timestamps within a series, using the first valid occurrence.
func TestGaugeSeriesDuplicateTimestampIgnored(t *testing.T) {
	// pod-1 has duplicate at t=100 with values 10 and 20
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 10), sample(100, 20), sample(105, 15),
		}},
	}

	got := processGaugeSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=100: only first value (10) counted
	if got[0].Value != 10 {
		t.Errorf("t=100: expected value 10 (first occurrence), got %v", got[0].Value)
	}
	// t=105: value 15
	if got[1].Value != 15 {
		t.Errorf("t=105: expected value 15, got %v", got[1].Value)
	}
}

// TestGaugeSeriesDuplicateAcrossSeries: duplicate timestamps across
// different series should be averaged (distinct series contributions).
func TestGaugeSeriesDuplicateAcrossSeries(t *testing.T) {
	// Both pods have t=100, but only first occurrence per series counts
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 10), sample(100, 20), sample(105, 30),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 40), sample(105, 50),
		}},
	}

	got := processGaugeSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=100: pod1 uses first value 10, pod2 uses first value 40 -> avg 25
	if got[0].Value != 25 {
		t.Errorf("t=100: expected avg 25, got %v", got[0].Value)
	}
	// t=105: pod1 value 30, pod2 value 50 -> avg 40
	if got[1].Value != 40 {
		t.Errorf("t=105: expected avg 40, got %v", got[1].Value)
	}
}

// TestGaugeSeriesDuplicateInMultipleSeriesPerTimestamp: each series tracks
// its own timestamps, so duplicates in one series don't affect others.
func TestGaugeSeriesDuplicateInMultipleSeriesPerTimestamp(t *testing.T) {
	// pod-1 has t=100 twice (values 10, 15), pod-2 has t=100 once (value 30)
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 10), sample(100, 15), sample(105, 20),
		}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{
			sample(100, 30), sample(105, 35),
		}},
	}

	got := processGaugeSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=100: pod1 uses first 10, pod2 uses 30 -> avg 20
	if got[0].Value != 20 {
		t.Errorf("t=100: expected avg 20, got %v", got[0].Value)
	}
}

// TestCounterFirstValidSampleEstablishesBaselineTimestamp: the first valid
// sample establishes the baseline timestamp; subsequent samples with same
// timestamp are ignored.
func TestCounterFirstValidSampleEstablishesBaselineTimestamp(t *testing.T) {
	// First valid sample at t=100 has value 100, next valid at t=105 has value 110
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(105, 110), sample(110, 120),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 2 {
		t.Fatalf("expected 2 observations, got %d: %+v", len(got), got)
	}
	// t=105: delta 10, t=110: delta 10
	if got[0].Value != 10 || got[1].Value != 10 {
		t.Errorf("expected deltas 10, 10, got %v, %v", got[0].Value, got[1].Value)
	}
}

// TestCounterFirstValidTimestampFirstOccurrenceBaseline: when the first valid
// timestamp occurs twice with conflicting values, only the first occurrence
// establishes the baseline; the duplicate contributes nothing to deltas.
func TestCounterFirstValidTimestampFirstOccurrenceBaseline(t *testing.T) {
	// Series has t=100 twice: first occurrence (value 100) establishes baseline,
	// second occurrence (value 150, conflicting) is skipped as duplicate.
	// Then t=105 has value 110, delta = 110 - 100 = 10.
	series := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{
			sample(100, 100), sample(100, 150), sample(105, 110),
		}},
	}

	got := processCounterSeries(series)
	if len(got) != 1 {
		t.Fatalf("expected 1 observation, got %d: %+v", len(got), got)
	}
	// t=105: delta = 110 - 100 = 10 (baseline from first t=100, duplicate skipped)
	if got[0].Value != 10 {
		t.Errorf("t=105: expected delta 10, got %v", got[0].Value)
	}
}
