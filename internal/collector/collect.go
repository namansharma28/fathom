// Window collection: fetches all registered signals over a time window.
package collector

import (
	"context"
	"fmt"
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

		// Aggregate across all labelled series (usually one per engine pod).
		// For counters take the last value (monotonic); for gauges average
		// the per-step values across series.
		obs := make([]Observation, 0, len(seriesList[0].Values))
		seriesCount := len(seriesList)

		for i := range seriesList[0].Values {
			tsFloat, ok := seriesList[0].Values[i][0].(float64)
			if !ok {
				continue
			}
			ts := time.Unix(int64(tsFloat), 0)

			var sum float64
			var valid int
			for _, s := range seriesList {
				if i >= len(s.Values) {
					continue
				}
				valStr, ok := s.Values[i][1].(string)
				if !ok {
					continue
				}
				v, err := strconv.ParseFloat(valStr, 64)
				if err != nil {
					continue
				}
				sum += v
				valid++
			}
			if valid == 0 {
				continue
			}
			obs = append(obs, Observation{Timestamp: ts, Value: sum / float64(valid)})
		}

		if len(obs) == 0 {
			continue
		}

		// Counters (monotonic totals) carry no per-window meaning as raw
		// values — a counter that only ever grows makes every incident mean
		// exceed its baseline. Convert to per-step deltas so statistics
		// describe the rate of advancement within each window. Counter
		// resets (process restarts) yield a 0 delta, not a negative one.
		if sig.Counter && len(obs) >= 2 {
			deltas := make([]Observation, 0, len(obs)-1)
			for i := 1; i < len(obs); i++ {
				d := obs[i].Value - obs[i-1].Value
				if d < 0 {
					d = 0
				}
				deltas = append(deltas, Observation{Timestamp: obs[i].Timestamp, Value: d})
			}
			obs = deltas
		}

		_ = seriesCount // aggregation across pods is a mean; per-pod grouping tracked in OPEN_QUESTIONS.md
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
