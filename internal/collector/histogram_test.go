package collector

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// ---------------------------------------------------------------------
// HistogramQuantile unit tests (known bucket distributions)
// ---------------------------------------------------------------------

func b(le float64, count float64) HistogramBucket {
	return HistogramBucket{Le: le, Count: count}
}

// TestHistogramQuantileKnownDistribution: the canonical 100-observation example.
// le=0.1:10, le=0.5:50, le=1.0:90, le=+Inf:100.
func TestHistogramQuantileKnownDistribution(t *testing.T) {
	buckets := []HistogramBucket{
		b(0.1, 10), b(0.5, 50), b(1.0, 90), b(math.Inf(1), 100),
	}

	cases := []struct {
		phi  float64
		want float64
	}{
		{0.50, 0.5},  // rank 50 -> exactly at le=0.5 boundary
		{0.25, 0.25}, // rank 25 -> 0.1 + (15/40)*0.4
		{0.95, 1.0},  // rank 95 falls in +Inf bucket -> lower bound 1.0
		{0.99, 1.0},  // rank 99 also in +Inf bucket -> 1.0
		{0.05, 0.05}, // rank 5 in first bucket: 0 + (5/10)*0.1
		{1.00, 1.0},  // rank 100 -> last finite boundary
		{0.00, 0.0},  // rank 0 -> first bucket, fraction 0 -> lower bound 0
	}
	for _, tc := range cases {
		got := HistogramQuantile(tc.phi, buckets)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("q(%v): want %v, got %v", tc.phi, tc.want, got)
		}
	}
}

// TestHistogramQuantileInterpolatesWithinBucket: rank strictly inside a bucket
// must linearly interpolate between the two bounds.
func TestHistogramQuantileInterpolatesWithinBucket(t *testing.T) {
	buckets := []HistogramBucket{
		b(1.0, 0), b(2.0, 100), b(math.Inf(1), 100),
	}
	// q(0.5): rank 50, bucket (1.0,2.0] holds all 100 -> 1.0 + 0.5*1.0 = 1.5
	got := HistogramQuantile(0.5, buckets)
	if math.Abs(got-1.5) > 1e-9 {
		t.Errorf("want 1.5, got %v", got)
	}
}

// TestHistogramQuantileUnsortedInput: buckets may arrive in any order.
func TestHistogramQuantileUnsortedInput(t *testing.T) {
	unsorted := []HistogramBucket{
		b(math.Inf(1), 100), b(1.0, 90), b(0.1, 10), b(0.5, 50),
	}
	if got := HistogramQuantile(0.5, unsorted); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("want 0.5, got %v", got)
	}
}

// TestHistogramQuantileEmptyAndZero: empty buckets and zero counts are safe.
func TestHistogramQuantileEmptyAndZero(t *testing.T) {
	if got := HistogramQuantile(0.95, nil); got != 0 {
		t.Errorf("nil buckets: want 0, got %v", got)
	}
	if got := HistogramQuantile(0.95, []HistogramBucket{b(1.0, 0), b(math.Inf(1), 0)}); got != 0 {
		t.Errorf("zero counts: want 0, got %v", got)
	}
}

// TestHistogramQuantileNoInfBucket: histogram without +Inf uses last count as total.
func TestHistogramQuantileNoInfBucket(t *testing.T) {
	buckets := []HistogramBucket{b(0.1, 10), b(0.5, 50), b(1.0, 90)}
	// total = 90 (last). q(0.95): rank 85.5 -> in (0.5,1.0] -> 0.5 + (35.5/40)*0.5
	got := HistogramQuantile(0.95, buckets)
	want := 0.5 + (35.5/40.0)*0.5
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("want %v, got %v", want, got)
	}
}

// ---------------------------------------------------------------------
// seriesWindowDelta unit tests
// ---------------------------------------------------------------------

func TestSeriesWindowDeltaBasic(t *testing.T) {
	s := Series{Values: [][2]interface{}{sample(100, 50), sample(105, 80), sample(110, 90)}}
	if got := seriesWindowDelta(s); got != 40 {
		t.Errorf("want 40, got %v", got)
	}
}

func TestSeriesWindowDeltaReset(t *testing.T) {
	// reset mid-window: end < start -> treat post-reset value as delta
	s := Series{Values: [][2]interface{}{sample(100, 500), sample(105, 20)}}
	if got := seriesWindowDelta(s); got != 20 {
		t.Errorf("want 20 after reset, got %v", got)
	}
}

func TestSeriesWindowDeltaSingleSample(t *testing.T) {
	// A single sample cannot yield a delta: must be 0 (prevents lifetime-value spikes).
	s := Series{Values: [][2]interface{}{sample(100, 12345)}}
	if got := seriesWindowDelta(s); got != 0 {
		t.Errorf("want 0 for single sample, got %v", got)
	}
}

func TestSeriesWindowDeltaMalformedValues(t *testing.T) {
	s := Series{Values: [][2]interface{}{{100, "not-a-number"}, {105, "80"}}}
	if got := seriesWindowDelta(s); got != 0 {
		t.Errorf("want 0 for malformed values, got %v", got)
	}
}

// TestSeriesWindowDeltaNegativeValueClamped: garbage negative post-reset value.
func TestSeriesWindowDeltaNegativeValueClamped(t *testing.T) {
	s := Series{Values: [][2]interface{}{sample(100, 100), sample(105, -5)}}
	if got := seriesWindowDelta(s); got != 0 {
		t.Errorf("want 0, got %v", got)
	}
}

// TestSeriesWindowDeltaMultipleResets: sequence 100 -> 150 -> 10 -> 40 -> 80
// Expected deltas: (150-100)=50, (reset to 10)=10, (40-10)=30, (80-40)=40.
// Total: 50+10+30+40 = 130.
func TestSeriesWindowDeltaMultipleResets(t *testing.T) {
	s := Series{Values: [][2]interface{}{
		sample(100, 100),
		sample(105, 150),
		sample(110, 10),
		sample(115, 40),
		sample(120, 80),
	}}
	if got := seriesWindowDelta(s); got != 130 {
		t.Errorf("want 130, got %v", got)
	}
}

// ---------------------------------------------------------------------
// CollectHistogram integration tests over httptest Prometheus
// ---------------------------------------------------------------------

// histPromAPI serves different result sets per query suffix so one test
// server can back _bucket, _sum and _count queries.
func histPromAPI(t *testing.T, bucketSeries, sumSeries, countSeries []Series) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	serve := func(series []Series) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			resp := map[string]interface{}{
				"status": "success",
				"data": map[string]interface{}{
					"resultType": "matrix",
					"result":     series,
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		}
	}
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		switch {
		case len(q) > 7 && q[len(q)-7:] == "_bucket":
			serve(bucketSeries)(w, r)
		case len(q) > 4 && q[len(q)-4:] == "_sum":
			serve(sumSeries)(w, r)
		case len(q) > 6 && q[len(q)-6:] == "_count":
			serve(countSeries)(w, r)
		default:
			serve(nil)(w, r)
		}
	})
	return httptest.NewServer(mux)
}

const histStep = 5 * time.Second

// TestCollectHistogramAggregatesAcrossInstances: two pods' bucket/sum/count
// deltas must sum across instances over the window.
func TestCollectHistogramAggregatesAcrossInstances(t *testing.T) {
	buckets := []Series{
		{Metric: map[string]string{"instance": "pod-1", "le": "0.1"}, Values: [][2]interface{}{sample(100, 10), sample(110, 20)}},
		{Metric: map[string]string{"instance": "pod-1", "le": "+Inf"}, Values: [][2]interface{}{sample(100, 100), sample(110, 200)}},
		{Metric: map[string]string{"instance": "pod-2", "le": "0.1"}, Values: [][2]interface{}{sample(100, 5), sample(110, 25)}},
		{Metric: map[string]string{"instance": "pod-2", "le": "+Inf"}, Values: [][2]interface{}{sample(100, 50), sample(110, 150)}},
	}
	sums := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 50), sample(110, 90)}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{sample(100, 25), sample(110, 65)}},
	}
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 100), sample(110, 200)}},
		{Metric: map[string]string{"instance": "pod-2"}, Values: [][2]interface{}{sample(100, 50), sample(110, 150)}},
	}

	srv := histPromAPI(t, buckets, sums, counts)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:test_metric",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err != nil {
		t.Fatalf("CollectHistogram: %v", err)
	}

	// count: (200-100)+(150-50) = 200
	if res.Count != 200 {
		t.Errorf("count: want 200, got %v", res.Count)
	}
	// sum: (90-50)+(65-25) = 80
	if res.Sum != 80 {
		t.Errorf("sum: want 80, got %v", res.Sum)
	}
	// le=0.1: (20-10)+(25-5) = 30; le=+Inf: 100+100=200
	le01, leInf := math.NaN(), math.NaN()
	for _, bk := range res.Buckets {
		if bk.Le == 0.1 {
			le01 = bk.Count
		}
		if math.IsInf(bk.Le, 1) {
			leInf = bk.Count
		}
	}
	if le01 != 30 {
		t.Errorf("le=0.1 aggregated: want 30, got %v", le01)
	}
	if leInf != 200 {
		t.Errorf("le=+Inf aggregated: want 200, got %v", leInf)
	}
	// mean = 80/200 = 0.4
	if math.Abs(res.Sum/res.Count-0.4) > 1e-9 {
		t.Errorf("mean: want 0.4, got %v", res.Sum/res.Count)
	}
}

// TestCollectHistogramUnavailableFallsBackToError: when Prometheus has no
// histogram series, CollectHistogram must fail (the caller then falls back
// to the P95 gauge path).
func TestCollectHistogramUnavailableFallsBackToError(t *testing.T) {
	srv := histPromAPI(t, nil, nil, nil)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:missing_metric",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err == nil {
		t.Fatalf("expected error for missing histogram, got result %+v", res)
	}
	if res != nil {
		t.Errorf("expected nil result on error, got %+v", res)
	}
}

// TestCollectHistogramIncompleteMissingCount: buckets exist but _count does
// not advance (no observations in window) -> invalid, must error.
func TestCollectHistogramIncompleteMissingCount(t *testing.T) {
	buckets := []Series{
		{Metric: map[string]string{"le": "0.1"}, Values: [][2]interface{}{sample(100, 10), sample(110, 20)}},
	}
	sums := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 5), sample(110, 10)}},
	}
	// count flat -> zero observations in window
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 50), sample(110, 50)}},
	}
	srv := histPromAPI(t, buckets, sums, counts)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:empty_window",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err == nil {
		t.Fatalf("expected error for zero-observation window, got %+v", res)
	}
}

// TestCollectHistogramMalformedBucketLabels: unparseable le labels are skipped;
// if none parse, the histogram is malformed -> error.
func TestCollectHistogramMalformedBucketLabels(t *testing.T) {
	buckets := []Series{
		{Metric: map[string]string{"le": "not-a-float"}, Values: [][2]interface{}{sample(100, 10), sample(110, 20)}},
		{Metric: map[string]string{"nole": ""}, Values: [][2]interface{}{sample(100, 1), sample(110, 2)}},
	}
	sums := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 5), sample(110, 10)}},
	}
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 50), sample(110, 60)}},
	}
	srv := histPromAPI(t, buckets, sums, counts)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:malformed",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err == nil {
		t.Fatalf("expected error for malformed buckets, got %+v", res)
	}
}

// TestCollectHistogramMissingPlusInfSynthesized: a histogram whose exposition
// lacks the +Inf bucket gets one synthesized at totalCount.
func TestCollectHistogramMissingPlusInfSynthesized(t *testing.T) {
	buckets := []Series{
		{Metric: map[string]string{"le": "0.1"}, Values: [][2]interface{}{sample(100, 10), sample(110, 30)}},
		{Metric: map[string]string{"le": "0.5"}, Values: [][2]interface{}{sample(100, 40), sample(110, 90)}},
	}
	sums := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 5), sample(110, 25)}},
	}
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 40), sample(110, 100)}},
	}
	srv := histPromAPI(t, buckets, sums, counts)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:no_inf",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err != nil {
		t.Fatalf("CollectHistogram: %v", err)
	}

	last := res.Buckets[len(res.Buckets)-1]
	if !math.IsInf(last.Le, 1) {
		t.Fatalf("expected synthesized +Inf bucket, got le=%v", last.Le)
	}
	if last.Count != 60 { // count delta 100-40 = 60
		t.Errorf("synthesized +Inf count: want 60, got %v", last.Count)
	}
}

// TestCollectHistogramCounterResetInBuckets: a pod restart mid-window must
// count only post-reset advancement, not go negative.
func TestCollectHistogramCounterResetInBuckets(t *testing.T) {
	buckets := []Series{
		// pod restarts: le=0.1 goes 40 -> 2 (reset), advancing +2 post-reset
		{Metric: map[string]string{"instance": "pod-1", "le": "0.1"}, Values: [][2]interface{}{sample(100, 40), sample(110, 2)}},
		{Metric: map[string]string{"instance": "pod-1", "le": "+Inf"}, Values: [][2]interface{}{sample(100, 80), sample(110, 10)}},
	}
	sums := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 40), sample(110, 5)}},
	}
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 80), sample(110, 10)}},
	}
	srv := histPromAPI(t, buckets, sums, counts)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:reset",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err != nil {
		t.Fatalf("CollectHistogram: %v", err)
	}

	for _, bk := range res.Buckets {
		if bk.Count < 0 {
			t.Errorf("negative bucket count after reset: le=%v count=%v", bk.Le, bk.Count)
		}
	}
	last := res.Buckets[len(res.Buckets)-1]
	if !math.IsInf(last.Le, 1) || last.Count != 10 {
		t.Errorf("want +Inf bucket count 10, got le=%v count=%v", last.Le, last.Count)
	}
}

// TestCollectHistogramEmptyWindowErrors: bucket series exist but with only a
// single sample (no delta possible) -> error, not fabricated zero stats.
func TestCollectHistogramEmptyWindowErrors(t *testing.T) {
	buckets := []Series{
		{Metric: map[string]string{"le": "0.1"}, Values: [][2]interface{}{sample(100, 10)}},
		{Metric: map[string]string{"le": "+Inf"}, Values: [][2]interface{}{sample(100, 50)}},
	}
	sums := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 5)}},
	}
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 50)}},
	}
	srv := histPromAPI(t, buckets, sums, counts)
	defer srv.Close()

	c := NewPromClient(srv.URL)
	res, err := c.CollectHistogram(context.Background(), "vllm:single_sample",
		time.Unix(100, 0), time.Unix(110, 0), histStep)
	if err == nil {
		t.Fatalf("expected error for single-sample window, got %+v", res)
	}
}

// TestCollectHistogramInvalidSumHandling verifies that missing/empty/insufficient _sum data
// triggers an error while genuine zero sums succeed.
func TestCollectHistogramInvalidSumHandling(t *testing.T) {
	buckets := []Series{
		{Metric: map[string]string{"le": "0.1"}, Values: [][2]interface{}{sample(100, 10), sample(110, 20)}},
		{Metric: map[string]string{"le": "+Inf"}, Values: [][2]interface{}{sample(100, 50), sample(110, 100)}},
	}
	counts := []Series{
		{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 50), sample(110, 100)}},
	}

	t.Run("missing sum returns error", func(t *testing.T) {
		srv := histPromAPI(t, buckets, nil, counts)
		defer srv.Close()
		c := NewPromClient(srv.URL)
		_, err := c.CollectHistogram(context.Background(), "vllm:test_metric",
			time.Unix(100, 0), time.Unix(110, 0), histStep)
		if err == nil {
			t.Fatal("expected error when _sum returns no data")
		}
	})

	t.Run("insufficient sum samples returns error", func(t *testing.T) {
		singleSampleSum := []Series{
			{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 10)}},
		}
		srv := histPromAPI(t, buckets, singleSampleSum, counts)
		defer srv.Close()
		c := NewPromClient(srv.URL)
		_, err := c.CollectHistogram(context.Background(), "vllm:test_metric",
			time.Unix(100, 0), time.Unix(110, 0), histStep)
		if err == nil {
			t.Fatal("expected error when _sum has single sample")
		}
	})

	t.Run("malformed sum values return error", func(t *testing.T) {
		malformedSum := []Series{
			{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{{float64(100), "not-a-number"}, sample(110, 20)}},
		}
		srv := histPromAPI(t, buckets, malformedSum, counts)
		defer srv.Close()
		c := NewPromClient(srv.URL)
		_, err := c.CollectHistogram(context.Background(), "vllm:test_metric",
			time.Unix(100, 0), time.Unix(110, 0), histStep)
		if err == nil {
			t.Fatal("expected error when _sum values are malformed")
		}
	})

	t.Run("genuine zero sum succeeds", func(t *testing.T) {
		zeroDeltaSum := []Series{
			{Metric: map[string]string{"instance": "pod-1"}, Values: [][2]interface{}{sample(100, 0), sample(110, 0)}},
		}
		srv := histPromAPI(t, buckets, zeroDeltaSum, counts)
		defer srv.Close()
		c := NewPromClient(srv.URL)
		res, err := c.CollectHistogram(context.Background(), "vllm:test_metric",
			time.Unix(100, 0), time.Unix(110, 0), histStep)
		if err != nil {
			t.Fatalf("unexpected error for genuine zero sum: %v", err)
		}
		if res.Sum != 0 {
			t.Errorf("sum: want 0, got %v", res.Sum)
		}
	})
}

// ---------------------------------------------------------------------
// Duplicate timestamp tests for seriesWindowDeltaChecked
// ---------------------------------------------------------------------

// TestSeriesWindowDeltaDuplicateTimestampFirstOccurrenceBaseline: when the
// first valid timestamp occurs twice with conflicting values, only the first
// occurrence establishes the baseline; the duplicate contributes nothing.
func TestSeriesWindowDeltaDuplicateTimestampFirstOccurrenceBaseline(t *testing.T) {
	// t=100 appears twice: first occurrence (value 100) establishes baseline,
	// second occurrence (value 150) is skipped as duplicate.
	// Then t=105 has value 110, delta = 110 - 100 = 10.
	s := Series{Values: [][2]interface{}{
		sample(100, 100), sample(100, 150), sample(105, 110),
	}}
	if got := seriesWindowDelta(s); got != 10 {
		t.Errorf("want 10, got %v", got)
	}
}

// TestSeriesWindowDeltaCheckedMultipleDuplicates: duplicate timestamps within
// a series are skipped, only the first occurrence at each timestamp counts.
func TestSeriesWindowDeltaCheckedMultipleDuplicates(t *testing.T) {
	// Sequence: t=100 (val 100), t=105 (val 110), t=105 (dup, skip), t=110 (val 120)
	// Expected: delta at t=105 = 110-100 = 10, delta at t=110 = 120-110 = 10
	// Total = 20, steps = 2
	s := Series{Values: [][2]interface{}{
		sample(100, 100), sample(105, 110), sample(105, 120), sample(110, 120),
	}}
	got, ok := seriesWindowDeltaChecked(s)
	if !ok {
		t.Fatalf("expected ok=true, got ok=false")
	}
	if got != 20 {
		t.Errorf("want 20, got %v", got)
	}
}
