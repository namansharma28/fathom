// Investigation orchestration: ties collector + stats + evaluator into
// a single evidence-backed investigation run.
package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/grafene/fathom/internal/collector"
)

// GateConfig carries the detection-gate + abstention tuning knobs (Phase 4C.2)
// that drive the two-stage diagnosis:
//
//   - AnomalyThreshold: the percentage-deviation clear threshold and the
//     fallback used when a signal has no valid Z-score.
//   - ZScoreThreshold: the absolute Z-score clear threshold (default 2.0 when
//     left at 0 / negative — a non-positive value is never intentional).
//   - AbstentionMargin: the Stage-2 gap below which the engine refuses to
//     name a single root cause (default 0.10 when nil; pointer to 0.0 disables).
type GateConfig struct {
	AnomalyThreshold float64
	ZScoreThreshold  float64
	AbstentionMargin *float64
}

// Investigator executes a full investigation over an incident window.
type Investigator struct {
	client    *collector.PromClient
	evaluator *HypothesisEvaluator
}

// NewInvestigator builds an investigator on top of a Prometheus client, with
// the detection-gate + abstention knobs from gate.
func NewInvestigator(client *collector.PromClient, gate GateConfig) *Investigator {
	return &Investigator{
		client: client,
		evaluator: &HypothesisEvaluator{
			AnomalyThreshold: gate.AnomalyThreshold,
			ZScoreThreshold:  gate.ZScoreThreshold,
			AbstentionMargin: gate.AbstentionMargin,
		},
	}
}

// ErrModelAmbiguity marks investigations that cannot proceed because a
// multi-model deployment is visible in Prometheus and no single model is
// configured (VLLM_MODEL). The message is actionable: it lists the models
// found and the exact configuration to set.
type ErrModelAmbiguity struct {
	Models []string
}

func (e *ErrModelAmbiguity) Error() string {
	return fmt.Sprintf(
		"multiple vLLM models are being served (%s) and no model is configured. "+
			"Set VLLM_MODEL=<model> (or add model selector to the request) and retry; "+
			"Fathom will not average unrelated models into one investigation.",
		strings.Join(e.Models, ", "))
}

// Request describes an investigation to execute.
type Request struct {
	ServiceName string    `json:"service_name"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
}

// Result is the complete investigation output (persisted to PostgreSQL).
type Result struct {
	Request     Request                   `json:"request"`
	ExecutedAt  time.Time                 `json:"executed_at"`
	Deltas      []DeltaCompare            `json:"signal_deltas"`
	Diagnosis   Diagnosis                 `json:"diagnosis"`
	WindowStats map[string][2]WindowStats `json:"window_stats"` // key -> [baseline, incident]
}

// Investigate runs baseline collection, incident collection, delta
// comparison, and hypothesis evaluation. It returns every intermediate
// artifact so the UI can render full evidence trails.
func (inv *Investigator) Investigate(ctx context.Context, req Request) (*Result, error) {
	if !req.EndTime.After(req.StartTime) {
		return nil, fmt.Errorf("incident window end must be after start")
	}

	// Multi-model guard: if the deployment serves several models and no model
	// selector is configured, refuse to average unrelated models' telemetry
	// into one investigation. Return an actionable configuration error.
	if inv.client.ModelSelector() == "" {
		models, err := inv.client.DiscoverModels(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Discovery failure must not block investigations on
			// single-model deployments; proceed unscoped.
		} else if len(models) > 1 {
			return nil, &ErrModelAmbiguity{Models: models}
		}
	}

	windowDur := req.EndTime.Sub(req.StartTime)
	baselineStart := req.StartTime.Add(-windowDur)
	baselineEnd := req.StartTime

	keys := []collector.SignalKey{
		collector.SignalTTFTP95,
		collector.SignalTPOTP95,
		collector.SignalQueueDepth,
		collector.SignalRunningReqs,
		collector.SignalKVCacheUsage,
		collector.SignalCompletedReqs,
		collector.SignalPreemptions,
		collector.SignalGPUUtil,
		collector.SignalGPUMemUsed,
		collector.SignalGPUTemp,
		collector.SignalAvgPrompt,
		collector.SignalArrivalRate,
	}

	step := 5 * time.Second

	baselineStats := make(map[collector.SignalKey]WindowStats)
	incidentStats := make(map[collector.SignalKey]WindowStats)

	for _, key := range keys {
		sig, ok := collector.GetSignal(key)
		if !ok {
			continue
		}

		// 1. Try classic histogram collection if signal has HistogramBase
		if sig.HistogramBase != "" {
			// Surface context cancellation errors immediately
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			hBase, errBase := inv.client.CollectHistogram(ctx, sig.HistogramBase, baselineStart, baselineEnd, step)
			if errBase != nil && ctx.Err() != nil {
				return nil, errBase
			}

			hInc, errInc := inv.client.CollectHistogram(ctx, sig.HistogramBase, req.StartTime, req.EndTime, step)
			if errInc != nil && ctx.Err() != nil {
				return nil, errInc
			}

			// Decided JOINTLY: only use histograms if both succeeded and have observations.
			if errBase == nil && hBase != nil && hBase.Count > 0 &&
				errInc == nil && hInc != nil && hInc.Count > 0 {
				baselineStats[key] = ComputeHistogramStats(*hBase, key, sig.Friendly, sig.Unit, baselineStart, baselineEnd)
				incidentStats[key] = ComputeHistogramStats(*hInc, key, sig.Friendly, sig.Unit, req.StartTime, req.EndTime)
				continue // Success: skip gauge fallback
			}
		}

		// 2. Fall back to gauge/series query for BOTH windows if histogram failed or was incomplete.
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		seriesMapB, errB := inv.client.CollectWindow(ctx, []collector.SignalKey{key}, baselineStart, baselineEnd, step)
		if errB != nil && ctx.Err() != nil {
			return nil, errB
		}
		if s, ok := seriesMapB[key]; ok {
			st := ComputeStats(s, baselineStart, baselineEnd)
			st.PreAggregated = sig.PreAggregated
			baselineStats[key] = st
		}

		seriesMapI, errI := inv.client.CollectWindow(ctx, []collector.SignalKey{key}, req.StartTime, req.EndTime, step)
		if errI != nil && ctx.Err() != nil {
			return nil, errI
		}
		if s, ok := seriesMapI[key]; ok {
			st := ComputeStats(s, req.StartTime, req.EndTime)
			st.PreAggregated = sig.PreAggregated
			incidentStats[key] = st
		}
	}

	deltas := make(map[collector.SignalKey]DeltaCompare)
	windowStatsMap := make(map[string][2]WindowStats)

	for _, key := range keys {
		incStats, incOK := incidentStats[key]
		if !incOK {
			continue
		}

		baseStats, baseOK := baselineStats[key]
		if !baseOK {
			sig, _ := collector.GetSignal(key)
			baseStats = WindowStats{
				Key:      key,
				Friendly: sig.Friendly,
				Unit:     sig.Unit,
				Start:    baselineStart,
				End:      baselineEnd,
			}
		}

		deltas[key] = CompareWindows(baseStats, incStats)
		windowStatsMap[string(key)] = [2]WindowStats{baseStats, incStats}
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
		WindowStats: windowStatsMap,
	}, nil
}
