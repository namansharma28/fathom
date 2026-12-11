// Investigation orchestration: ties collector + stats + evaluator into
// a single evidence-backed investigation run.
package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/grafene/fathom/internal/collector"
)

// Investigator executes a full investigation over an incident window.
type Investigator struct {
	client    *collector.PromClient
	evaluator *HypothesisEvaluator
}

// NewInvestigator builds an investigator on top of a Prometheus client.
func NewInvestigator(client *collector.PromClient, anomalyThreshold float64) *Investigator {
	return &Investigator{
		client:    client,
		evaluator: &HypothesisEvaluator{AnomalyThreshold: anomalyThreshold},
	}
}

// Request describes an investigation to execute.
type Request struct {
	ServiceName string    `json:"service_name"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
}

// Result is the complete investigation output (persisted to PostgreSQL).
type Result struct {
	Request     Request                     `json:"request"`
	ExecutedAt  time.Time                   `json:"executed_at"`
	Deltas      []DeltaCompare              `json:"signal_deltas"`
	Diagnosis   Diagnosis                   `json:"diagnosis"`
	WindowStats map[string][2]WindowStats   `json:"window_stats"` // key -> [baseline, incident]
}

// Investigate runs baseline collection, incident collection, delta
// comparison, and hypothesis evaluation. It returns every intermediate
// artifact so the UI can render full evidence trails.
func (inv *Investigator) Investigate(ctx context.Context, req Request) (*Result, error) {
	if !req.EndTime.After(req.StartTime) {
		return nil, fmt.Errorf("incident window end must be after start")
	}
	windowDur := req.EndTime.Sub(req.StartTime)
	baselineStart := req.StartTime.Add(-windowDur)
	baselineEnd := req.StartTime

	keys := []collector.SignalKey{
		collector.SignalTTFTP95,
		collector.SignalTPOTP95,
		collector.SignalQueueDepth,
		collector.SignalRunningReqs,
		collector.SignalSwappedReqs,
		collector.SignalKVCacheUsage,
		collector.SignalPreemptions,
		collector.SignalAvgPromptTokens,
		collector.SignalArrivalRate,
		collector.SignalGPUUtil,
		collector.SignalGPUMemUsed,
		collector.SignalGPUTemp,
	}

	step := 5 * time.Second

	baselineSeries, err := inv.client.CollectWindow(ctx, keys, baselineStart, baselineEnd, step)
	if err != nil {
		return nil, fmt.Errorf("collect baseline window: %w", err)
	}
	incidentSeries, err := inv.client.CollectWindow(ctx, keys, req.StartTime, req.EndTime, step)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("collect incident window: %w", err)
	}

	deltas := make(map[collector.SignalKey]DeltaCompare)
	windowStats := make(map[string][2]WindowStats)

	for key, incSeries := range incidentSeries {
		incStats := ComputeStats(incSeries, req.StartTime, req.EndTime)

		baseSeries, ok := baselineSeries[key]
		if !ok {
			// No baseline data (e.g. incident at process start): use flat zero baseline.
			baseStats := WindowStats{Key: key, Friendly: incSeries.FriendlyName, Unit: incSeries.Unit, Start: baselineStart, End: baselineEnd}
			deltas[key] = CompareWindows(baseStats, incStats)
			windowStats[string(key)] = [2]WindowStats{baseStats, incStats}
			continue
		}

		baseStats := ComputeStats(baseSeries, baselineStart, baselineEnd)
		deltas[key] = CompareWindows(baseStats, incStats)
		windowStats[string(key)] = [2]WindowStats{baseStats, incStats}
	}

	if len(deltas) == 0 {
		return nil, fmt.Errorf("no incident-window telemetry available between %s and %s", req.StartTime.Format(time.RFC3339), req.EndTime.Format(time.RFC3339))
	}

	diagnosis := inv.evaluator.Evaluate(deltas)

	// Deterministic ordering for stable output.
	orderedDeltas := make([]DeltaCompare, 0, len(deltas))
	for _, key := range keys {
		if d, ok := deltas[key]; ok {
			orderedDeltas = append(orderedDeltas, d)
		}
	}

	return &Result{
		Request:     req,
		ExecutedAt:  time.Now().UTC(),
		Deltas:      orderedDeltas,
		Diagnosis:   diagnosis,
		WindowStats: windowStats,
	}, nil
}
