// Package engine implements Fathom's deterministic, evidence-driven
// diagnosis pipeline: statistics, hypothesis evaluation, and evidence
// generation. No LLM involvement — all conclusions derive from measured data.
package engine

import (
	"math"
	"sort"
	"time"

	"github.com/grafene/fathom/internal/collector"
)

// WindowStats summarizes a signal over one time window.
//
// Percentile Calculation Limitations & Methodological Notes:
//  1. Raw Metric Series: For raw observations (e.g. queue depth, cache usage),
//     P50/P95/P99 are exact empirical quantiles computed via linear interpolation
//     over the sorted window sample set.
//  2. Pre-Aggregated Gauges: When underlying Prometheus metrics are pre-calculated
//     per-scrape gauge summaries (e.g. vllm:time_to_first_token_seconds_p95),
//     sample statistics represent a "quantile of quantiles". The mean describes
//     average tail latency across evaluation steps, while Max represents the peak
//     step degradation.
//  3. Native Histogram Buckets: When Prometheus histogram buckets are available
//     (vllm:time_to_first_token_seconds_bucket{le=...}), whole-window quantiles
//     are estimated via histogram_quantile over rate/increase across the full window,
//     yielding mathematically defensible observation-level quantiles across all replicas.
type WindowStats struct {
	Key             collector.SignalKey `json:"key"`
	Friendly        string              `json:"friendly_name"`
	Unit            string              `json:"unit"`
	Mean            float64             `json:"mean"`
	P50             float64             `json:"p50"`
	P95             float64             `json:"p95"`
	P99             float64             `json:"p99"`
	Max             *float64            `json:"max"`
	StdDev          *float64            `json:"std_dev"`
	Count           int                 `json:"sample_count"`
	Start           time.Time           `json:"window_start"`
	End             time.Time           `json:"window_end"`
	PreAggregated   bool                `json:"pre_aggregated,omitempty"`   // true if underlying signal was step P95 gauge
	HistogramSource bool                `json:"histogram_source,omitempty"` // true if calculated from histogram buckets

	// SaturationDwell is the fraction (0..1) of window samples at or above a
	// signal-specific saturation threshold, or nil when the signal has no
	// meaningful capacity notion (or no samples). For KV cache usage (a 0-1
	// ratio) the threshold is 0.90: dwell time at/near capacity is the
	// physically meaningful saturation measure, because preemption cycles
	// oscillate the gauge as blocks are released and reclaimed — the mean and
	// P95 both land below absolute thresholds even when the cache is pinned
	// for most of the window.
	SaturationDwell *float64 `json:"saturation_dwell,omitempty"`
}

// kvSaturationThreshold is the KV cache usage ratio at/above which the
// scheduler has effectively no free blocks to allocate (real vLLM preempts
// and recompute in this region; the simulator swaps in only below 0.92).
const kvSaturationThreshold = 0.90

// ComputeStats derives summary statistics for a signal series.
func ComputeStats(series collector.SignalSeries, start, end time.Time) WindowStats {
	vals := make([]float64, 0, len(series.Observations))
	for _, o := range series.Observations {
		if !o.Timestamp.Before(start) && !o.Timestamp.After(end) {
			vals = append(vals, o.Value)
		}
	}

	stats := WindowStats{
		Key:      series.Key,
		Friendly: series.FriendlyName,
		Unit:     series.Unit,
		Count:    len(vals),
		Start:    start,
		End:      end,
	}
	if len(vals) == 0 {
		return stats
	}

	sort.Float64s(vals)

	var sum float64
	for _, v := range vals {
		sum += v
	}
	stats.Mean = sum / float64(len(vals))
	stats.P50 = percentile(vals, 0.50)
	stats.P95 = percentile(vals, 0.95)
	stats.P99 = percentile(vals, 0.99)
	maxVal := vals[len(vals)-1]
	stats.Max = &maxVal

	var variance float64
	for _, v := range vals {
		d := v - stats.Mean
		variance += d * d
	}
	stdDev := math.Sqrt(variance / float64(len(vals)))
	stats.StdDev = &stdDev

	stats.SaturationDwell = saturationDwell(series.Key, vals)

	return stats
}

// saturationDwell computes the fraction of samples at/above the signal's
// capacity threshold. Only signals with a bounded 0..1 capacity-ratio
// semantics participate; everything else returns nil (unknown, omitted).
func saturationDwell(key collector.SignalKey, sortedVals []float64) *float64 {
	var threshold float64
	switch key {
	case collector.SignalKVCacheUsage:
		threshold = kvSaturationThreshold
	default:
		return nil
	}
	if len(sortedVals) == 0 {
		return nil
	}
	atOrAbove := 0
	for _, v := range sortedVals {
		if v >= threshold {
			atOrAbove++
		}
	}
	frac := float64(atOrAbove) / float64(len(sortedVals))
	return &frac
}

// ComputeHistogramStats derives WindowStats from a classic Prometheus HistogramResult.
func ComputeHistogramStats(res collector.HistogramResult, key collector.SignalKey, friendly, unit string, start, end time.Time) WindowStats {
	mean := 0.0
	if res.Count > 0 {
		mean = res.Sum / res.Count
	}

	p50 := collector.HistogramQuantile(0.50, res.Buckets)
	p95 := collector.HistogramQuantile(0.95, res.Buckets)
	p99 := collector.HistogramQuantile(0.99, res.Buckets)

	var maxVal *float64
	var prevCount float64
	hasObservationsInFiniteBuckets := false
	var highestFiniteLe float64

	for _, b := range res.Buckets {
		if math.IsInf(b.Le, 1) {
			if b.Count > prevCount {
				// Observations in +Inf bucket -> Max is truly unknown
				maxVal = nil
			} else if hasObservationsInFiniteBuckets {
				// No observations in +Inf, use the highest finite bound that had observations
				m := highestFiniteLe
				maxVal = &m
			}
			break
		}
		if b.Count > prevCount {
			hasObservationsInFiniteBuckets = true
			highestFiniteLe = b.Le
		}
		prevCount = b.Count
	}

	return WindowStats{
		Key:             key,
		Friendly:        friendly,
		Unit:            unit,
		Mean:            mean,
		P50:             p50,
		P95:             p95,
		P99:             p99,
		Max:             maxVal,
		StdDev:          nil,
		Count:           int(res.Count),
		Start:           start,
		End:             end,
		PreAggregated:   false,
		HistogramSource: true,
	}
}

// percentile computes the p-th (0..1) percentile of a sorted slice.
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := p * float64(len(sorted)-1)
	lower := int(math.Floor(idx))
	upper := int(math.Ceil(idx))
	if lower == upper {
		return sorted[lower]
	}
	frac := idx - float64(lower)
	return sorted[lower]*(1-frac) + sorted[upper]*frac
}

// DeltaCompare compares baseline vs incident statistics for one signal.
type DeltaCompare struct {
	Key           collector.SignalKey `json:"key"`
	Friendly      string              `json:"friendly_name"`
	Unit          string              `json:"unit"`
	BaselineMean  float64             `json:"baseline_mean"`
	IncidentMean  float64             `json:"incident_mean"`
	BaselineP95   float64             `json:"baseline_p95"`
	IncidentP95   float64             `json:"incident_p95"`
	PctChangeMean float64             `json:"pct_change_mean"`
	PctChangeP95  float64             `json:"pct_change_p95"`
	ZScore        *float64            `json:"z_score"` // incident mean deviation vs baseline distribution
	// SaturationDwell is the incident-window fraction of samples at/above the
	// signal's capacity threshold (KV cache: ratio >= 0.90), nil when the
	// signal has no capacity semantics. Exposed so evidence consumers can see
	// dwell-time-at-capacity directly.
	SaturationDwell *float64 `json:"saturation_dwell,omitempty"`
	// StatSource discloses how the P95 values were derived so evidence
	// consumers can weigh them accordingly: "histogram_buckets" (whole-window
	// observation-level quantiles from Prometheus histogram counters) or
	// "pre_aggregated_gauge" (quantile-of-quantiles over per-step P95 gauges).
	StatSource string `json:"stat_source,omitempty"`
}

// CompareWindows computes deltas between baseline and incident statistics.
func CompareWindows(baseline, incident WindowStats) DeltaCompare {
	cmp := DeltaCompare{
		Key:          incident.Key,
		Friendly:     incident.Friendly,
		Unit:         incident.Unit,
		BaselineMean: baseline.Mean,
		IncidentMean: incident.Mean,
		BaselineP95:  baseline.P95,
		IncidentP95:  incident.P95,
	}

	if baseline.Mean > 0 {
		cmp.PctChangeMean = ((incident.Mean - baseline.Mean) / baseline.Mean) * 100.0
	} else if incident.Mean > 0 {
		cmp.PctChangeMean = 100.0
	}
	if baseline.P95 > 0 {
		cmp.PctChangeP95 = ((incident.P95 - baseline.P95) / baseline.P95) * 100.0
	} else if incident.P95 > 0 {
		cmp.PctChangeP95 = 100.0
	}

	if baseline.StdDev != nil && *baseline.StdDev > 1e-9 {
		z := (incident.Mean - baseline.Mean) / *baseline.StdDev
		cmp.ZScore = &z
	}

	cmp.SaturationDwell = incident.SaturationDwell

	if incident.HistogramSource && baseline.HistogramSource {
		cmp.StatSource = "histogram_buckets"
	} else if incident.HistogramSource || baseline.HistogramSource {
		cmp.StatSource = "mixed_histogram_and_gauge"
	} else if incident.PreAggregated || baseline.PreAggregated {
		cmp.StatSource = "pre_aggregated_gauge"
	} else {
		cmp.StatSource = "raw_observations"
	}

	if incident.HistogramSource {
		cmp.BaselineMean = baseline.Mean
		cmp.IncidentMean = incident.Mean
	}

	return cmp
}
