// Package collector classic Prometheus histogram handling.
package collector

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// HistogramBucket holds a cumulative observation count for an upper bound.
type HistogramBucket struct {
	Le    float64 `json:"le"`
	Count float64 `json:"count"`
}

// HistogramResult holds the aggregated observation count, sum, and buckets over a window.
type HistogramResult struct {
	Key     SignalKey         `json:"key"`
	Count   float64           `json:"count"`
	Sum     float64           `json:"sum"`
	Buckets []HistogramBucket `json:"buckets"`
}

// CollectHistogram collects classic Prometheus histogram series (<base>_bucket, _sum, _count)
// over [start, end] and calculates window deltas aggregated across labelled instances.
// If the histogram metric is absent, empty, or malformed, it returns an error.
func (c *PromClient) CollectHistogram(ctx context.Context, baseMetric string, start, end time.Time, step time.Duration) (*HistogramResult, error) {
	bucketQuery := baseMetric + "_bucket"
	sumQuery := baseMetric + "_sum"
	countQuery := baseMetric + "_count"

	bucketSeries, err := c.QueryRange(ctx, bucketQuery, start, end, step)
	if err != nil || len(bucketSeries) == 0 {
		return nil, fmt.Errorf("histogram bucket query %s failed or returned no data: %v", bucketQuery, err)
	}

	sumSeries, sumErr := c.QueryRange(ctx, sumQuery, start, end, step)
	if sumErr != nil || len(sumSeries) == 0 {
		return nil, fmt.Errorf("histogram sum query %s failed or returned no data: %v", sumQuery, sumErr)
	}
	countSeries, _ := c.QueryRange(ctx, countQuery, start, end, step)

	// Process total count delta across instances
	totalCount := processMetricWindowDelta(countSeries)
	if totalCount <= 0 {
		return nil, fmt.Errorf("histogram %s count delta is <= 0 (no observations in window)", baseMetric)
	}

	// The sum must be genuinely computable: at least one series with >=2
	// parseable, distinct-timestamp samples. A genuine zero delta (valid
	// series, flat counter) passes; unavailable or malformed sums do not.
	totalSum, sumComputable := processMetricWindowDeltaChecked(sumSeries)
	if !sumComputable {
		return nil, fmt.Errorf("histogram %s sum series is unavailable or malformed: no computable window delta", baseMetric)
	}

	// Map upper bound Le -> aggregated count delta
	bucketDeltas := make(map[float64]float64)

	for _, s := range bucketSeries {
		leStr := s.Metric["le"]
		if leStr == "" {
			continue
		}

		var le float64
		if leStr == "+Inf" || leStr == "+inf" || leStr == "Inf" || leStr == "inf" {
			le = math.Inf(1)
		} else {
			var parseErr error
			le, parseErr = strconv.ParseFloat(leStr, 64)
			if parseErr != nil {
				continue
			}
		}

		delta := seriesWindowDelta(s)
		bucketDeltas[le] += delta
	}

	if len(bucketDeltas) == 0 {
		return nil, fmt.Errorf("no valid bucket labels found for %s_bucket", baseMetric)
	}

	bounds := make([]float64, 0, len(bucketDeltas))
	for b := range bucketDeltas {
		bounds = append(bounds, b)
	}
	sort.Float64s(bounds)

	buckets := make([]HistogramBucket, 0, len(bounds))
	for _, b := range bounds {
		buckets = append(buckets, HistogramBucket{
			Le:    b,
			Count: bucketDeltas[b],
		})
	}

	// Ensure +Inf bucket exists and equals totalCount
	hasInf := false
	for i, b := range buckets {
		if math.IsInf(b.Le, 1) {
			hasInf = true
			if buckets[i].Count < totalCount {
				buckets[i].Count = totalCount
			}
			break
		}
	}
	if !hasInf {
		buckets = append(buckets, HistogramBucket{Le: math.Inf(1), Count: totalCount})
	}

	// Monotonicity clamp (fix floating-point scrape artifacts)
	for i := 1; i < len(buckets); i++ {
		if buckets[i].Count < buckets[i-1].Count {
			buckets[i].Count = buckets[i-1].Count
		}
	}

	return &HistogramResult{
		Count:   totalCount,
		Sum:     totalSum,
		Buckets: buckets,
	}, nil
}

// seriesWindowDelta computes the total counter advancement for a series over
// the window, summing per-step deltas with per-step reset handling (mirrors
// processCounterSeries). Endpoint-only deltas (last - first) undercount when
// a counter resets twice or more within the window (e.g. a crashlooping pod
// during an incident); per-step accumulation stays correct in that case.
func seriesWindowDelta(s Series) float64 {
	d, _ := seriesWindowDeltaChecked(s)
	return d
}

// seriesWindowDeltaChecked returns the accumulated window delta for one series
// along with whether at least one valid delta step could be computed (i.e. the
// series carries >=2 parseable, distinct-timestamp samples). The boolean lets
// callers distinguish a genuine zero delta from uncomputable/malformed data.
func seriesWindowDeltaChecked(s Series) (float64, bool) {
	if len(s.Values) < 2 {
		return 0, false // a single sample gives no delta over time
	}

	var total float64
	var prevVal float64
	hasPrev := false
	prevTs := int64(-1)
	steps := 0

	for _, valPair := range s.Values {
		tsFloat, ok := valPair[0].(float64)
		if !ok {
			continue
		}
		tsSec := int64(tsFloat)
		if tsSec == prevTs {
			continue // duplicate timestamp: never double-count
		}

		valStr, ok := valPair[1].(string)
		if !ok {
			continue
		}
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
			continue
		}

		if !hasPrev {
			// First valid sample is the baseline; its accumulated lifetime
			// value must never surface as an in-window delta.
			prevVal = val
			hasPrev = true
			prevTs = tsSec
			continue
		}

		delta := val - prevVal
		if delta < 0 {
			// Counter reset (e.g. process restart): count post-reset progress.
			if val >= 0 {
				delta = val
			} else {
				delta = 0
			}
		}
		total += delta
		steps++
		prevVal = val
		prevTs = tsSec
	}

	return total, steps > 0
}

// processMetricWindowDelta sums net window deltas across multiple labelled series.
func processMetricWindowDelta(seriesList []Series) float64 {
	var total float64
	for _, s := range seriesList {
		total += seriesWindowDelta(s)
	}
	return total
}

// processMetricWindowDeltaChecked sums net window deltas across series and
// reports whether any series yielded a computable delta. Used for _sum: a
// histogram is only valid for investigation when a real sum delta exists —
// unavailable/malformed sums must not be conflated with a genuine zero.
func processMetricWindowDeltaChecked(seriesList []Series) (float64, bool) {
	var total float64
	anyValid := false
	for _, s := range seriesList {
		d, ok := seriesWindowDeltaChecked(s)
		if ok {
			anyValid = true
		}
		total += d
	}
	return total, anyValid
}

// HistogramQuantile calculates the phi-th quantile (0 <= phi <= 1) from cumulative bucket counts
// using Prometheus standard linear bucket interpolation.
func HistogramQuantile(phi float64, buckets []HistogramBucket) float64 {
	if len(buckets) == 0 {
		return 0
	}

	sorted := make([]HistogramBucket, len(buckets))
	copy(sorted, buckets)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Le < sorted[j].Le })

	totalCount := sorted[len(sorted)-1].Count
	if totalCount <= 0 {
		return 0
	}

	rank := phi * totalCount

	targetIdx := -1
	for i, b := range sorted {
		if b.Count >= rank {
			targetIdx = i
			break
		}
	}

	if targetIdx == -1 {
		return sorted[len(sorted)-1].Le
	}

	targetBucket := sorted[targetIdx]

	if math.IsInf(targetBucket.Le, 1) {
		if targetIdx == 0 {
			return 0
		}
		return sorted[targetIdx-1].Le
	}

	var lowerBound float64
	var prevCount float64
	if targetIdx > 0 {
		lowerBound = sorted[targetIdx-1].Le
		prevCount = sorted[targetIdx-1].Count
	}

	upperBound := targetBucket.Le
	bucketCount := targetBucket.Count - prevCount

	if bucketCount <= 0 {
		return upperBound
	}

	fraction := (rank - prevCount) / bucketCount
	return lowerBound + fraction*(upperBound-lowerBound)
}
