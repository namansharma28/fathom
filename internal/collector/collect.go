// Window collection: fetches all registered signals over a time window.
package collector

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// CollectWindow fetches every signal's series over [start, end].
// Signals whose queries return no data are skipped (not an error) so the
// engine can degrade gracefully when a real cluster lacks a given metric.
func (c *PromClient) CollectWindow(ctx context.Context, keys []SignalKey, start, end time.Time, step time.Duration) (map[SignalKey]SignalSeries, error) {
	out := make(map[SignalKey]SignalSeries, len(keys))

	for _, key := range keys {
		sig, ok := signals[key]
		if !ok {
			continue
		}

		seriesList, err := c.QueryRange(ctx, sig.PromQL, start, end, step)
		if err != nil {
			return nil, fmt.Errorf("collect %s: %w", key, err)
		}
		if len(seriesList) == 0 {
			continue // signal absent from this Prometheus; skip silently
		}

		var obs []Observation
		if sig.Counter {
			obs = processCounterSeries(seriesList)
		} else {
			obs = processGaugeSeries(seriesList)
		}

		if len(obs) == 0 {
			continue
		}

		out[key] = SignalSeries{
			Key:          sig.Key,
			FriendlyName: sig.Friendly,
			Unit:         sig.Unit,
			Observations: obs,
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("no telemetry signals found in window %s..%s", start.Format(time.RFC3339), end.Format(time.RFC3339))
	}
	return out, nil
}

// processCounterSeries processes monotonic counter series from multiple labelled
// streams (e.g. multiple pod replicas). For each stream, per-step deltas are
// calculated independently with reset protection. A newly appearing series'
// initial value is treated as a baseline (delta 0), preventing its lifetime
// accumulated total from manifesting as a false incident spike. Per-step deltas
// are summed across all active streams for each timestamp.
func processCounterSeries(seriesList []Series) []Observation {
	if len(seriesList) == 0 {
		return nil
	}

	tsDeltas := make(map[int64]float64)

	for _, s := range seriesList {
		if len(s.Values) < 2 {
			continue // a single sample gives no rate or delta over time
		}

		var prevVal float64
		hasPrev := false
		prevTs := int64(-1)

		for _, valPair := range s.Values {
			tsFloat, ok := valPair[0].(float64)
			if !ok {
				continue
			}
			tsSec := int64(tsFloat)

			// Guard against duplicate timestamps within one series (Prometheus
			// should never emit these, but double-counted deltas or a phantom
			// reset would otherwise corrupt per-step aggregation).
			// Use -1 as initial sentinel so first valid timestamp is always accepted.
			if tsSec == prevTs {
				continue
			}

			valStr, ok := valPair[1].(string)
			if !ok {
				continue
			}
			currVal, err := strconv.ParseFloat(valStr, 64)
			if err != nil || math.IsNaN(currVal) || math.IsInf(currVal, 0) {
				continue
			}

			if !hasPrev {
				// First sample of this series in the window:
				// Do not emit currVal as a delta! Treat as initial baseline for this series.
				prevVal = currVal
				prevTs = tsSec // establish baseline timestamp for this series
				hasPrev = true
				continue
			}

			delta := currVal - prevVal
			if delta < 0 {
				// Counter reset (e.g. process restart)
				if currVal >= 0 {
					delta = currVal
				} else {
					delta = 0
				}
			}

			tsDeltas[tsSec] += delta
			prevVal = currVal
			prevTs = tsSec
		}
	}

	if len(tsDeltas) == 0 {
		return nil
	}

	timestamps := make([]int64, 0, len(tsDeltas))
	for ts := range tsDeltas {
		timestamps = append(timestamps, ts)
	}
	sort.Slice(timestamps, func(i, j int) bool { return timestamps[i] < timestamps[j] })

	obs := make([]Observation, 0, len(timestamps))
	for _, ts := range timestamps {
		obs = append(obs, Observation{
			Timestamp: time.Unix(ts, 0).UTC(),
			Value:     tsDeltas[ts],
		})
	}
	return obs
}

// processGaugeSeries averages gauge values across active series at each timestamp.
// Uses per-series timestamp tracking to ignore duplicate timestamps within a
// series, taking the first valid occurrence at each timestamp.
//
// Limitations: Averaging pre-aggregated gauge metrics across pods approximates
// cluster state; extreme outlier pods may be diluted in cluster averages.
func processGaugeSeries(seriesList []Series) []Observation {
	if len(seriesList) == 0 {
		return nil
	}

	type gaugeAcc struct {
		sum   float64
		count int
	}
	tsMap := make(map[int64]*gaugeAcc)

	for _, s := range seriesList {
		// Track seen timestamps per series to ignore duplicates within each series
		seenInSeries := make(map[int64]bool)

		for _, valPair := range s.Values {
			tsFloat, ok := valPair[0].(float64)
			if !ok {
				continue
			}
			tsSec := int64(tsFloat)

			// Guard against duplicate timestamps within one series.
			// Only the first occurrence at each timestamp is counted.
			if seenInSeries[tsSec] {
				continue
			}

			valStr, ok := valPair[1].(string)
			if !ok {
				continue
			}
			// Reject NaN/Inf samples (parseable by strconv but never valid
			// telemetry): one poisoned sample would otherwise make the whole
			// timestamp average NaN and break downstream JSON marshalling.
			v, err := strconv.ParseFloat(valStr, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}

			// Mark this timestamp as seen within this series
			seenInSeries[tsSec] = true

			acc, ok := tsMap[tsSec]
			if !ok {
				acc = &gaugeAcc{}
				tsMap[tsSec] = acc
			}
			acc.sum += v
			acc.count++
		}
	}

	if len(tsMap) == 0 {
		return nil
	}

	timestamps := make([]int64, 0, len(tsMap))
	for ts := range tsMap {
		timestamps = append(timestamps, ts)
	}
	sort.Slice(timestamps, func(i, j int) bool { return timestamps[i] < timestamps[j] })

	obs := make([]Observation, 0, len(timestamps))
	for _, ts := range timestamps {
		acc := tsMap[ts]
		obs = append(obs, Observation{
			Timestamp: time.Unix(ts, 0).UTC(),
			Value:     acc.sum / float64(acc.count),
		})
	}
	return obs
}
