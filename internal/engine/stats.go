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
type WindowStats struct {
	Key      collector.SignalKey `json:"key"`
	Friendly string              `json:"friendly_name"`
	Unit     string              `json:"unit"`
	Mean     float64             `json:"mean"`
	P50      float64             `json:"p50"`
	P95      float64             `json:"p95"`
	P99      float64             `json:"p99"`
	Max      float64             `json:"max"`
	StdDev   float64             `json:"std_dev"`
	Count    int                 `json:"sample_count"`
	Start    time.Time           `json:"window_start"`
	End      time.Time           `json:"window_end"`
}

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
	stats.Max = vals[len(vals)-1]

	var variance float64
	for _, v := range vals {
		d := v - stats.Mean
		variance += d * d
	}
	stats.StdDev = math.Sqrt(variance / float64(len(vals)))

	return stats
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
	ZScore        float64             `json:"z_score"` // incident mean deviation vs baseline distribution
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
		// Constant-zero baseline jumping to a nonzero incident mean: percentage
		// is mathematically undefined, but the jump is unambiguous. Use a
		// sentinel so evaluator gates (pct > threshold) fire.
		cmp.PctChangeMean = 100.0
	}
	if baseline.P95 > 0 {
		cmp.PctChangeP95 = ((incident.P95 - baseline.P95) / baseline.P95) * 100.0
	} else if incident.P95 > 0 {
		cmp.PctChangeP95 = 100.0
	}

	// Z-score: how many baseline standard deviations the incident mean sits at.
	// Absolute-jump fallback: pct change is 0 when baseline.Mean == 0, and z
	// is 0 when baseline.StdDev == 0 — a constant-zero baseline jumping to a
	// large incident mean would otherwise pass both gates undetected.
	if baseline.StdDev > 1e-9 {
		cmp.ZScore = (incident.Mean - baseline.Mean) / baseline.StdDev
	}

	return cmp
}
