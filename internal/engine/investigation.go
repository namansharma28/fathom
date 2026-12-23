// Investigation orchestrates a full investigation over an incident window.
package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/grafene/fathom/internal/collector"
)

// GateConfig carries the detection-gate + abstention tuning knobs (Phase 4C.2)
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
	client        *collector.PromClient
	evaluator     *HypothesisEvaluator
	telemetryOpts collector.TelemetryOptions
}

// NewInvestigator builds an investigator on top of a Prometheus client, with
// the detection-gate + abstention knobs from gate and the telemetry tuning
// knobs from opts (Phase 4D.2.4.3). Callers may derive opts from
// configuration via collector.DefaultTelemetryOptions.
//
// Phase 4D.2.4.3.2: validates opts (key sets + durations) up front. A
// returned error means the configuration is unusable — an empty mandatory
// slice, overlapping or duplicated keys, or non-positive durations — and the
// caller must not proceed with an Investigator built on such options.
func NewInvestigator(client *collector.PromClient, gate GateConfig, opts collector.TelemetryOptions) (*Investigator, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	if err := opts.ValidateDurations(); err != nil {
		return nil, err
	}
	return &Investigator{
		client: client,
		evaluator: &HypothesisEvaluator{
			AnomalyThreshold: gate.AnomalyThreshold,
			ZScoreThreshold:  gate.ZScoreThreshold,
			AbstentionMargin: gate.AbstentionMargin,
		},
		telemetryOpts: opts,
	}, nil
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
//
// TelemetryErrors is populated only when the K=2 freshness barrier did not
// complete before its deadline; in that case Diagnosis is the unavailable
// diagnosis (empty Status) and Deltas/WindowStats are empty — the trial is
// archived with the timeout recorded and diagnosis marked unavailable.
type Result struct {
	Request         Request                    `json:"request"`
	ExecutedAt      time.Time                  `json:"executed_at"`
	Deltas          []DeltaCompare             `json:"signal_deltas"`
	Diagnosis       Diagnosis                  `json:"diagnosis"`
	WindowStats     map[string][2]WindowStats  `json:"window_stats"` // key -> [baseline, incident]
	TelemetryErrors []collector.TelemetryError `json:"telemetry_errors,omitempty"`
}

// Investigate runs baseline collection, incident collection, delta
// comparison, and hypothesis evaluation. It returns every intermediate
// artifact so the UI can render full evidence trails.
//
// Key behaviors per spec §1.1-1.7, §2.1-2.3, §6:
//   - Baseline is collected as an immutable FrozenDataset over
//     [t_inject-BaselineDuration, t_inject) (half-open) BEFORE simulator reset.
//   - Incident telemetry is collected over [t_inject, t_inject+InvestigationDuration]
//     with continuous K=2 freshness barrier monitoring.
//   - If K=2 barrier succeeds → build deltas from archived datasets and call Evaluate().
//   - If K=2 barrier fails → mark diagnosis unavailable (freshness timeout),
//     never invoke Evaluate(), record TelemetryErrorFreshnessTimeout.
//   - The fixed observation window always completes; freshness timeout does NOT
//     convert to NO_INCIDENT or silently alter trial status.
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

	tInject := req.StartTime
	// Phase 4D.2.4.3.2: durations are validated (strictly positive) in
	// NewInvestigator, so no silent fallbacks here.
	baselineDur := inv.telemetryOpts.BaselineDuration
	baselineStart := tInject.Add(-baselineDur)
	baselineEnd := tInject
	incidentEnd := tInject.Add(inv.telemetryOpts.InvestigationDuration)

	keys := inv.telemetryOpts.Keys
	if len(keys) == 0 {
		// Defensive: validated options always carry Keys, so this fallback
		// only runs if an Investigator was built bypassing NewInvestigator.
		// DefaultTelemetryOptions now validates; ignore its error here since
		// the default key set itself (MandatoryKeys/OptionalKeys) is always
		// valid.
		def, _ := collector.DefaultTelemetryOptions(inv.telemetryOpts.InvestigationDuration, baselineDur, inv.telemetryOpts.ScrapeInterval)
		keys = def.Keys
	}
	// ScrapeInterval is validated > 0 in NewInvestigator.
	step := inv.telemetryOpts.ScrapeInterval

	// 1. Collect baseline as immutable FrozenDataset over
	//    [t_inject-BaselineDuration, t_inject) (half-open interval). This
	//    snapshot is retained independently of mutable engine objects for the
	//    entire investigation.
	baselineDataset, err := inv.client.CollectAndFreeze(ctx, keys, baselineStart, baselineEnd, step, true)
	if err != nil {
		// CollectAndFreeze only errors when nothing at all was usable; a
		// per-key absence is recorded in CollectionMetadata instead. Fall
		// back to an empty dataset and proceed with whatever we have.
		baselineDataset = &collector.FrozenDataset{
			WindowStart: baselineStart,
			WindowEnd:   baselineEnd,
			HalfOpen:    true,
			Series:      []collector.SeriesSamples{},
		}
	}

	// 2. Collect incident telemetry over [t_inject, t_inject+InvestigationDuration]
	//    with K=2 freshness barrier monitoring.
	barrier := collector.NewFreshnessBarrier(
		tInject,
		incidentEnd,
		incidentEnd, // deadline defaults to the investigation end
		step,
		inv.telemetryOpts.MandatoryKeys,
		inv.telemetryOpts.OptionalKeys,
	)

	incidentDataset, err := inv.client.CollectAndFreeze(ctx, keys, tInject, incidentEnd, step, false)
	if err != nil {
		incidentDataset = &collector.FrozenDataset{
			WindowStart: tInject,
			WindowEnd:   incidentEnd,
			HalfOpen:    false,
			Series:      []collector.SeriesSamples{},
		}
	}

	// Record each series with the freshness barrier as samples arrive
	// conceptually. CollectAndFreeze returns the full dataset; iterate to record.
	for i := range incidentDataset.Series {
		ss := &incidentDataset.Series[i]
		if ss.Key != "" {
			barrier.Record(ss.Key, ss)
		}
	}

	// 3. Check freshness barrier outcome
	barrierComplete := barrier.AllSatisfied()

	// 4. If barrier succeeds, build deltas from archived datasets and evaluate.
	if barrierComplete {
		deltas, windowStatsMap, err := inv.buildWindowStats(ctx, keys, baselineDataset, incidentDataset, baselineStart, tInject, incidentEnd, step)
		if err != nil {
			return nil, err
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

	// 5. Barrier failed (freshness timeout) — mark diagnosis unavailable.
	//    NEVER invoke Evaluate(), never create a diagnosis status via
	//    Evaluate(). The fixed observation window always completes; a
	//    freshness timeout does NOT convert to NO_INCIDENT or silently alter
	//    trial status. Diagnosis.Status is empty ("unavailable") — the
	//    explicit, non-empty "NO_INCIDENT" status is never produced here.
	//
	// We still compute window stats so the archive is complete; we do not
	// populate Deltas, because Evaluate() was never called.
	_, windowStatsMap, _ := inv.buildWindowStats(ctx, keys, baselineDataset, incidentDataset, baselineStart, tInject, incidentEnd, step)

	missing := barrier.MissingMandatory()
	deadline := barrier.Deadline
	timeout := collector.TelemetryError{
		Kind:        collector.TelemetryErrorFreshnessTimeout,
		Series:      fmt.Sprintf("%d of %d mandatory series unsatisfied", len(missing), len(inv.telemetryOpts.MandatoryKeys)),
		Detail:      fmt.Sprintf("K=2 freshness barrier did not complete: missing %v", missing),
		Deadline:    deadline,
		WindowStart: tInject,
		WindowEnd:   incidentEnd,
	}

	diagnosis := Diagnosis{
		Status:                     "",
		LikelyCause:                "",
		Confidence:                 "",
		ConfidenceScore:            0,
		Summary:                    "freshness barrier timeout — diagnosis unavailable",
		Findings:                   nil,
		DetectionSignals:           nil,
		InsufficientEvidenceReason: "freshness_timeout",
		Alternatives:               nil,
		Recommendations:            nil,
		Verification:               nil,
	}

	orderedDeltas := []DeltaCompare{} // empty: Evaluate() was never called

	return &Result{
		Request:         req,
		ExecutedAt:      time.Now().UTC(),
		Deltas:          orderedDeltas,
		Diagnosis:       diagnosis,
		WindowStats:     windowStatsMap,
		TelemetryErrors: []collector.TelemetryError{timeout},
	}, nil
}

// buildWindowStats computes the [baseline, incident] WindowStats pair and the
// per-signal deltas for every key, using the two frozen datasets.
//
// Per key, classic histogram collection is attempted first when the signal
// declares a HistogramBase; histogram-derived stats are used only when BOTH
// windows produced histogram observations (joint decision), otherwise the
// gauge/series fallback path is taken and PreAggregated is honored. A key
// with no incident-window observations is skipped entirely (no zero-fill);
// a missing baseline is represented by a zero-filled WindowStats carrying the
// signal's friendly name, unit, and window bounds.
//
// It returns a Go error ("no incident-window telemetry available ...") when
// every key was skipped — i.e. nothing usable was collected for the
// incident window — so callers can distinguish "no data" from a barrier
// timeout (which is a Result, not an error).
func (inv *Investigator) buildWindowStats(
	ctx context.Context,
	keys []collector.SignalKey,
	baseline, incident *collector.FrozenDataset,
	baselineStart, incidentStart, incidentEnd time.Time,
	step time.Duration,
) (map[collector.SignalKey]DeltaCompare, map[string][2]WindowStats, error) {
	baselineStats := make(map[collector.SignalKey]WindowStats)
	incidentStats := make(map[collector.SignalKey]WindowStats)

	for _, key := range keys {
		sig, ok := collector.GetSignal(key)
		if !ok {
			continue
		}

		// Surface context cancellation errors immediately
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		// 1. Try classic histogram collection if signal has HistogramBase
		if sig.HistogramBase != "" {
			hBase, errBase := inv.client.CollectHistogram(ctx, sig.HistogramBase, baselineStart, incidentStart, step)
			if errBase != nil && ctx.Err() != nil {
				return nil, nil, errBase
			}

			hInc, errInc := inv.client.CollectHistogram(ctx, sig.HistogramBase, incidentStart, incidentEnd, step)
			if errInc != nil && ctx.Err() != nil {
				return nil, nil, errInc
			}

			// Decided JOINTLY: only use histograms if both succeeded and have observations.
			if errBase == nil && hBase != nil && hBase.Count > 0 &&
				errInc == nil && hInc != nil && hInc.Count > 0 {
				baselineStats[key] = ComputeHistogramStats(*hBase, key, sig.Friendly, sig.Unit, baselineStart, incidentStart)
				incidentStats[key] = ComputeHistogramStats(*hInc, key, sig.Friendly, sig.Unit, incidentStart, incidentEnd)
				continue // Success: skip gauge fallback
			}
		}

		// 2. Fall back to gauge/series samples from the frozen datasets if
		//    the histogram path was not attempted or did not succeed for both windows.
		if ss := incident.SeriesByKey(key); ss != nil && len(ss.Samples) > 0 {
			obs := convertSeriesSamplesToObservations(ss.Samples, incidentStart, incidentEnd)
			signal := collector.SignalSeries{Key: key, FriendlyName: ss.Friendly, Unit: ss.Unit, Observations: obs}
			st := ComputeStats(signal, incidentStart, incidentEnd)
			st.PreAggregated = sig.PreAggregated
			incidentStats[key] = st
		}

		if ss := baseline.SeriesByKey(key); ss != nil && len(ss.Samples) > 0 {
			obs := convertSeriesSamplesToObservations(ss.Samples, baselineStart, incidentStart)
			signal := collector.SignalSeries{Key: key, FriendlyName: ss.Friendly, Unit: ss.Unit, Observations: obs}
			st := ComputeStats(signal, baselineStart, incidentStart)
			st.PreAggregated = sig.PreAggregated
			baselineStats[key] = st
		}
	}

	deltas := make(map[collector.SignalKey]DeltaCompare)
	windowStatsMap := make(map[string][2]WindowStats)

	for _, key := range keys {
		incStats, incOK := incidentStats[key]
		if !incOK {
			// No incident-window observations for this key: skip entirely
			// rather than zero-fill, so absence is never mistaken for evidence.
			continue
		}

		baseStats, baseOK := baselineStats[key]
		if !baseOK {
			// Baseline missing: carry a zero-filled WindowStats so the
			// comparison still reports "delta vs. no baseline" honestly.
			sig, _ := collector.GetSignal(key)
			baseStats = WindowStats{
				Key:      key,
				Friendly: sig.Friendly,
				Unit:     sig.Unit,
				Start:    baselineStart,
				End:      incidentStart,
			}
		}

		delta := CompareWindows(baseStats, incStats)
		deltas[key] = delta
		windowStatsMap[string(key)] = [2]WindowStats{baseStats, incStats}
	}

	if len(deltas) == 0 {
		return nil, nil, fmt.Errorf(
			"no incident-window telemetry available between %s and %s",
			incidentStart.Format(time.RFC3339), incidentEnd.Format(time.RFC3339))
	}

	return deltas, windowStatsMap, nil
}

// convertSeriesSamplesToObservations maps collector.Sample slices to
// collector.Observation slices, filtering to the [start, end] window (both
// bounds inclusive; the caller passes the appropriate window bounds, and
// baseline half-open exclusion was already applied at collection time).
func convertSeriesSamplesToObservations(samples []collector.Sample, start, end time.Time) []collector.Observation {
	obs := make([]collector.Observation, 0, len(samples))
	for _, s := range samples {
		if !s.Timestamp.Before(start) && !s.Timestamp.After(end) {
			obs = append(obs, collector.Observation{
				Timestamp: s.Timestamp,
				Value:     s.Value,
			})
		}
	}
	return obs
}
