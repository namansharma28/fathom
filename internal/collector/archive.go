// Frozen telemetry collection for investigation windows (Phase 4D.2.4.3).
//
// CollectAndFreeze snapshots a set of signals over one window into an
// immutable FrozenDataset that is retained independently of mutable engine
// objects for the entire investigation. FreshnessBarrier implements the K=2
// freshness requirement: two consecutive valid samples within one scrape
// interval establish that a mandatory series is fresh.
package collector

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"
)

// TelemetryOptions carries the investigation telemetry tuning knobs through
// to the engine (Phase 4D.2.4.3):
//   - InvestigationDuration: the fixed incident observation window length
//     ([t_inject, t_inject+InvestigationDuration]).
//   - BaselineDuration: how far back from t_inject the baseline window
//     extends ([t_inject-BaselineDuration, t_inject), half-open).
//   - ScrapeInterval: the configured scrape interval, used both as the
//     Prometheus query step and as the maximum permitted gap between
//     consecutive samples in the K=2 freshness barrier.
//   - Keys: every signal queried for both windows (stable order).
//   - MandatoryKeys: series that must satisfy K=2 for a diagnosis to proceed.
//     nil means "no mandatory keys" (vacuous barrier success); an explicitly
//     empty slice is rejected by Validate when other keys are present.
//   - OptionalKeys: absent optional series never fail the barrier.
type TelemetryOptions struct {
	InvestigationDuration time.Duration
	BaselineDuration      time.Duration
	ScrapeInterval        time.Duration
	Keys                  []SignalKey
	MandatoryKeys         []SignalKey
	OptionalKeys          []SignalKey
}

// Validate enforces the freshness-configuration invariants on these options
// (Phase 4D.2.4.3.2):
//
//   - MandatoryKeys must be non-nil (an empty mandatory set makes the K=2
//     barrier vacuously true — diagnosis would always proceed even with no
//     fresh data at all). A nil MandatoryKeys is tolerated for callers that
//     intentionally run without a barrier, but an explicitly empty slice is
//     rejected to catch the "forgot to set mandatory keys" bug.
//   - No key may appear in both MandatoryKeys and OptionalKeys: a series
//     cannot be both gated and optional.
//   - No key may appear twice within MandatoryKeys or twice within
//     OptionalKeys (deterministic deduplication is the caller's choice, but
//     a duplicated key must at minimum not silently pass).
func (o *TelemetryOptions) Validate() error {
	if o.MandatoryKeys != nil && len(o.MandatoryKeys) == 0 {
		return fmt.Errorf("telemetry: MandatoryKeys must not be an empty slice (use nil to disable the barrier)")
	}
	// Detect mandatory/optional overlap.
	mandatorySet := make(map[SignalKey]struct{}, len(o.MandatoryKeys))
	for _, k := range o.MandatoryKeys {
		mandatorySet[k] = struct{}{}
	}
	optionalSet := make(map[SignalKey]struct{}, len(o.OptionalKeys))
	for _, k := range o.OptionalKeys {
		optionalSet[k] = struct{}{}
	}
	for k := range mandatorySet {
		if _, dup := optionalSet[k]; dup {
			return fmt.Errorf("telemetry: key %s appears in both MandatoryKeys and OptionalKeys", k)
		}
	}
	// Detect duplicates within MandatoryKeys.
	seenMandatory := make(map[SignalKey]int, len(o.MandatoryKeys))
	for i, k := range o.MandatoryKeys {
		seenMandatory[k]++
		if seenMandatory[k] == 2 {
			return fmt.Errorf("telemetry: key %s appears more than once in MandatoryKeys (index %d)", k, i)
		}
	}
	// Detect duplicates within OptionalKeys.
	seenOptional := make(map[SignalKey]int, len(o.OptionalKeys))
	for i, k := range o.OptionalKeys {
		seenOptional[k]++
		if seenOptional[k] == 2 {
			return fmt.Errorf("telemetry: key %s appears more than once in OptionalKeys (index %d)", k, i)
		}
	}
	return nil
}

// ValidateDurations enforces that the duration fields are strictly positive.
// This is a separate check from Validate (which covers key sets) so that
// callers that only need to validate durations can do so without needing a
// fully-populated key set.
func (o *TelemetryOptions) ValidateDurations() error {
	if o.InvestigationDuration <= 0 {
		return fmt.Errorf("telemetry: InvestigationDuration must be > 0, got %s", o.InvestigationDuration)
	}
	if o.BaselineDuration <= 0 {
		return fmt.Errorf("telemetry: BaselineDuration must be > 0, got %s", o.BaselineDuration)
	}
	if o.ScrapeInterval <= 0 {
		return fmt.Errorf("telemetry: ScrapeInterval must be > 0, got %s", o.ScrapeInterval)
	}
	return nil
}

// MandatoryKeys are the series the K=2 freshness barrier requires.
// Without a fresh TTFT/TPOT/queue/running/concurrency/completion picture the
// engine cannot separate the four incident hypotheses, so these gate the
// diagnosis.
var MandatoryKeys = []SignalKey{
	SignalTTFTP95,
	SignalTPOTP95,
	SignalQueueDepth,
	SignalRunningReqs,
	SignalKVCacheUsage,
	SignalCompletedReqs,
}

// OptionalKeys are supplementary series that inform but never gate the
// diagnosis: their absence or staleness must not fail the barrier.
var OptionalKeys = []SignalKey{
	SignalPreemptions,
	SignalGPUUtil,
	SignalGPUMemUsed,
	SignalGPUTemp,
	SignalAvgPrompt,
	SignalArrivalRate,
}

// DefaultTelemetryOptions builds the default TelemetryOptions from the
// configured investigation/baseline durations and scrape interval, with Keys
// being the union of MandatoryKeys and OptionalKeys (mandatory first, stable
// order).
//
// Phase 4D.2.4.3.2: validates the key sets and durations before returning so
// that configuration errors are caught at construction time, not at
// Investigate() time. It returns a non-nil error when either Validate() or
// ValidateDurations() fails.
func DefaultTelemetryOptions(investigationDuration, baselineDuration, scrapeInterval time.Duration) (TelemetryOptions, error) {
	mandatory := append([]SignalKey{}, MandatoryKeys...)
	optional := append([]SignalKey{}, OptionalKeys...)
	opts := TelemetryOptions{
		InvestigationDuration: investigationDuration,
		BaselineDuration:      baselineDuration,
		ScrapeInterval:        scrapeInterval,
		Keys:                  append(append([]SignalKey{}, mandatory...), optional...),
		MandatoryKeys:         mandatory,
		OptionalKeys:          optional,
	}
	if err := opts.Validate(); err != nil {
		return opts, err
	}
	if err := opts.ValidateDurations(); err != nil {
		return opts, err
	}
	return opts, nil
}

// TelemetryErrorKind classifies how a collection failure is represented,
// keeping the distinction between trial execution status and diagnosis status
// intact (a freshness timeout is an infrastructure/evaluation error — never
// silently converted into NO_INCIDENT, and never surfaced as a diagnosis).
type TelemetryErrorKind string

const (
	// TelemetryErrorFreshnessTimeout means the K=2 freshness barrier did not
	// complete before the deadline measured from t_inject. The observation
	// window still completes fully; the trial is archived with the timeout
	// recorded and diagnosis is marked unavailable.
	TelemetryErrorFreshnessTimeout TelemetryErrorKind = "telemetry_freshness_barrier_timeout"
	// TelemetryErrorCollection means a Prometheus query error, context
	// cancellation, or invalid/non-finite sample prevented collecting a signal.
	TelemetryErrorCollection TelemetryErrorKind = "telemetry_collection_error"
	// TelemetryErrorMissingSeries means a mandatory series was absent or stale
	// for the entire window, so freshness can never be established for it.
	TelemetryErrorMissingSeries TelemetryErrorKind = "telemetry_missing_series"
)

// TelemetryError carries a typed collection failure. Kind determines how the
// caller (the investigator / API layer) treats the error: freshness timeouts
// and missing mandatory series are infra errors (trial failed, diagnosis
// unavailable), never NO_INCIDENT.
type TelemetryError struct {
	Kind        TelemetryErrorKind
	SignalKey   SignalKey // empty when the error is not tied to a single signal
	Series      string    // series identity (metric name or label set) when known
	Detail      string    // human-readable description
	Deadline    time.Time // barrier deadline when Kind == TelemetryErrorFreshnessTimeout
	WindowStart time.Time // window the error pertains to
	WindowEnd   time.Time
}

func (e *TelemetryError) Error() string {
	switch e.Kind {
	case TelemetryErrorFreshnessTimeout:
		return fmt.Sprintf("telemetry freshness barrier timed out for %s: deadline %s (window %s..%s)",
			e.Series, e.Deadline.Format(time.RFC3339),
			e.WindowStart.Format(time.RFC3339), e.WindowEnd.Format(time.RFC3339))
	case TelemetryErrorMissingSeries:
		return fmt.Sprintf("telemetry missing/stale mandatory series %s in window %s..%s",
			e.Series, e.WindowStart.Format(time.RFC3339), e.WindowEnd.Format(time.RFC3339))
	default:
		return fmt.Sprintf("telemetry collection error for %s: %s (window %s..%s)",
			e.Series, e.Detail, e.WindowStart.Format(time.RFC3339), e.WindowEnd.Format(time.RFC3339))
	}
}

// Sample is a single collected telemetry observation for one series at one
// timestamp, exactly as returned by Prometheus.
type Sample struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// SeriesSamples holds all deduplicated samples for one series within one
// collection window, preserving scrape order (by timestamp) and any
// duplicate-timestamp diagnostics.
type SeriesSamples struct {
	Series   string    `json:"series"` // metric name (+ distinguishing labels) identifying the series
	Friendly string    `json:"friendly_name"`
	Unit     string    `json:"unit"`
	Key      SignalKey `json:"key,omitempty"`
	Samples  []Sample  `json:"samples"` // deduplicated, sorted by timestamp
	Start    time.Time `json:"window_start"`
	End      time.Time `json:"window_end"`
	// DuplicateCount records how many (series, timestamp) duplicates were
	// collapsed during collection for this series (diagnostics only — they
	// never count as separate scrapes toward K=2).
	//
	// Collection is batch: a single QueryRange returns a matrix whose rows
	// are already deduplicated by Prometheus, so in practice this field is
	// reserved and remains 0 — CollectAndFreeze does not currently encounter
	// or collapse duplicates. It is retained in the schema for future
	// incremental collection where repeated Record() calls can produce
	// duplicates, at which point it will be populated.
	DuplicateCount int `json:"duplicate_count"`
	// RejectedCount records samples dropped because they were invalid
	// (non-finite, unparseable) or outside the window.
	RejectedCount int `json:"rejected_count"`
}

// IsFreshnessEligible reports whether this series' samples can satisfy the
// K=2 barrier: two distinct qualifying timestamps >= t_inject within the
// incident window, each separated by at most one scrape interval.
// Duplicates are deduped upstream and cannot satisfy K=2.
func (ss *SeriesSamples) IsFreshnessEligible(tInject time.Time, deadline time.Time, scrapeInterval time.Duration) bool {
	qualifying := ss.QualifyingTimestamps(tInject, deadline)
	if len(qualifying) < 2 {
		return false
	}
	// K=2: the first two consecutive qualifying samples must both arrive
	// before (or exactly at) the deadline, and the inter-scrape gap between
	// them must not exceed one full scrape interval.
	gap := qualifying[1].Sub(qualifying[0])
	return gap <= scrapeInterval
}

// QualifyingTimestamps returns the deduplicated sample timestamps that fall
// within [tInject, deadline] (inclusive at both ends), sorted ascending.
// Timestamps before t_inject never count toward the barrier.
// Each timestamp is returned at most once, ensuring distinct values for the
// K=2 freshness barrier check.
func (ss *SeriesSamples) QualifyingTimestamps(tInject, deadline time.Time) []time.Time {
	seen := make(map[time.Time]bool)
	var out []time.Time
	for _, s := range ss.Samples {
		ts := s.Timestamp
		// Skip if before tInject or after deadline
		if ts.Before(tInject) || ts.After(deadline) {
			continue
		}
		// Dedupe: only include each timestamp once
		if seen[ts] {
			continue
		}
		seen[ts] = true
		out = append(out, ts)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

// FrozenDataset is an immutable snapshot of telemetry samples collected over
// one window (baseline or incident). Once built it must not be mutated; it
// is retained independently of mutable engine/response objects for the
// entire investigation.
type FrozenDataset struct {
	WindowStart time.Time       `json:"window_start"`
	WindowEnd   time.Time       `json:"window_end"`
	HalfOpen    bool            `json:"half_open"` // true when [start, end); false when [start, end]
	Series      []SeriesSamples `json:"series"`
	// CollectionMetadata records per-series collection facts (sample counts,
	// duplicates dropped, errors encountered) so the evaluator and manifest
	// can reason about data quality.
	CollectionMetadata map[string]CollectionMeta `json:"collection_metadata"`
}

// CollectionMeta records deterministic collection diagnostics for one series.
type CollectionMeta struct {
	Key            SignalKey  `json:"key"`
	Series         string     `json:"series"`
	SampleCount    int        `json:"sample_count"`
	DuplicateCount int        `json:"duplicate_count"`
	RejectedCount  int        `json:"rejected_count"`
	FirstTimestamp *time.Time `json:"first_timestamp,omitempty"`
	LastTimestamp  *time.Time `json:"last_timestamp,omitempty"`
	Errors         []string   `json:"errors,omitempty"`
}

// SeriesByKey returns the SeriesSamples for the given SignalKey, or nil.
func (ds *FrozenDataset) SeriesByKey(key SignalKey) *SeriesSamples {
	for i := range ds.Series {
		if ds.Series[i].Key == key {
			return &ds.Series[i]
		}
	}
	return nil
}

// HasSeries reports whether any samples were collected for the given key.
func (ds *FrozenDataset) HasSeries(key SignalKey) bool {
	ss := ds.SeriesByKey(key)
	return ss != nil && len(ss.Samples) > 0
}

// CollectAndFreeze queries Prometheus over [start, end] with the given step
// for each key, deduplicates samples by (series, timestamp), validates values
// (rejects NaN/Inf/unparseable), and returns an immutable FrozenDataset.
// It returns (nil, error) only when no signal produced any usable data at
// all; per-key absence is recorded in CollectionMetadata rather than failing
// the whole collection.
//
// When halfOpen is true the window is [start, end): samples exactly at
// `end` are excluded, so the baseline window [t_inject - BaselineDuration,
// t_inject) never overlaps the incident window that starts at t_inject.
func (c *PromClient) CollectAndFreeze(ctx context.Context, keys []SignalKey, start, end time.Time, step time.Duration, halfOpen bool) (*FrozenDataset, error) {
	if step <= 0 {
		step = 5 * time.Second
	}
	if !end.After(start) {
		return nil, fmt.Errorf("freeze window end %s must be after start %s", end.Format(time.RFC3339), start.Format(time.RFC3339))
	}

	ds := &FrozenDataset{
		WindowStart:        start,
		WindowEnd:          end,
		HalfOpen:           halfOpen,
		Series:             []SeriesSamples{},
		CollectionMetadata: make(map[string]CollectionMeta, len(keys)),
	}

	anyData := false
	for _, key := range keys {
		sig, ok := GetSignal(key)
		if !ok {
			ds.CollectionMetadata[string(key)] = CollectionMeta{
				Key:    key,
				Errors: []string{"unknown signal key"},
			}
			continue
		}

		seriesList, err := c.QueryRange(ctx, sig.PromQL, start, end, step)
		if err != nil {
			ds.CollectionMetadata[string(key)] = CollectionMeta{
				Key:    key,
				Series: sig.PromQL,
				Errors: []string{err.Error()},
			}
			continue
		}
		if len(seriesList) == 0 {
			// Series absent from this backend for the whole window: record
			// absence, do not fail the collection.
			ds.CollectionMetadata[string(key)] = CollectionMeta{
				Key:    key,
				Series: sig.PromQL,
				Errors: []string{"no series returned"},
			}
			continue
		}

		var obs []Observation
		if sig.Counter {
			obs = processCounterSeries(seriesList)
		} else {
			obs = processGaugeSeries(seriesList)
		}

		samples := make([]Sample, 0, len(obs))
		rejected := 0
		for _, o := range obs {
			// Half-open windows exclude the boundary sample exactly at `end`,
			// so the frozen baseline never overlaps the incident window.
			if halfOpen && !o.Timestamp.Before(end) {
				rejected++
				continue
			}
			if math.IsNaN(o.Value) || math.IsInf(o.Value, 0) {
				rejected++
				continue
			}
			samples = append(samples, Sample{Timestamp: o.Timestamp, Value: o.Value})
		}

		ss := SeriesSamples{
			Series:        sig.PromQL,
			Friendly:      sig.Friendly,
			Unit:          sig.Unit,
			Key:           key,
			Samples:       samples,
			Start:         start,
			End:           end,
			RejectedCount: rejected,
		}
		ds.Series = append(ds.Series, ss)

		meta := CollectionMeta{
			Key:           key,
			Series:        sig.PromQL,
			SampleCount:   len(samples),
			RejectedCount: rejected,
		}
		if len(samples) > 0 {
			anyData = true
			first, last := samples[0].Timestamp, samples[len(samples)-1].Timestamp
			meta.FirstTimestamp = &first
			meta.LastTimestamp = &last
		}
		ds.CollectionMetadata[string(key)] = meta
	}

	if !anyData {
		return nil, fmt.Errorf("no telemetry signals produced usable data in window %s..%s", start.Format(time.RFC3339), end.Format(time.RFC3339))
	}
	return ds, nil
}

// FreshnessBarrier monitors the K=2 freshness requirement for mandatory
// series as samples arrive during the incident window. The deadline is
// measured from t_inject (spec §1.1); a sample exactly at the deadline
// counts (inclusive boundary, spec §1.4). The barrier is monitored
// continuously — each newly collected sample can move a series from
// unsatisfied to satisfied — but it never terminates the observation window
// (spec §1.6).
type FreshnessBarrier struct {
	TInject          time.Time     `json:"t_inject"`
	InvestigationEnd time.Time     `json:"investigation_end"`
	Deadline         time.Time     `json:"deadline"` // t_inject (barrier deadline must fall within or at end of window)
	ScrapeInterval   time.Duration `json:"scrape_interval"`
	MandatoryKeys    []SignalKey   `json:"mandatory_keys"`
	OptionalKeys     []SignalKey   `json:"optional_keys"` // absent optional series never fail the barrier

	datasets  map[SignalKey]*SeriesSamples // key -> latest collected dataset (mutated only by Record)
	satisfied map[SignalKey]bool           // keys that have met K=2
	failed    map[SignalKey]bool           // keys that have definitively failed (deadline passed without K=2)
}

// NewFreshnessBarrier constructs a barrier whose deadline is measured from
// t_inject. By default the deadline equals the investigation end; callers may
// pass an earlier bound.
func NewFreshnessBarrier(tInject, investigationEnd, deadline time.Time, scrapeInterval time.Duration, mandatory, optional []SignalKey) *FreshnessBarrier {
	return &FreshnessBarrier{
		TInject:          tInject,
		InvestigationEnd: investigationEnd,
		Deadline:         deadline,
		ScrapeInterval:   scrapeInterval,
		MandatoryKeys:    mandatory,
		OptionalKeys:     optional,
		datasets:         make(map[SignalKey]*SeriesSamples),
		satisfied:        make(map[SignalKey]bool),
		failed:           make(map[SignalKey]bool),
	}
}

// Record incrementally incorporates a newly collected sample set for one key.
// It is safe to call repeatedly as scrape results arrive during the window.
// Returns true if this call newly satisfied a mandatory series.
func (b *FreshnessBarrier) Record(key SignalKey, samples *SeriesSamples) bool {
	if samples == nil {
		return false
	}
	b.datasets[key] = samples

	mandatory := false
	for _, mk := range b.MandatoryKeys {
		if mk == key {
			mandatory = true
			break
		}
	}
	if !mandatory {
		return false
	}
	if b.satisfied[key] {
		return false
	}
	if b.IsSatisfied(key, samples) {
		b.satisfied[key] = true
		return true
	}
	return false
}

// IsSatisfied reports whether the given series currently meets the K=2
// barrier: two distinct qualifying timestamps >= t_inject and <= deadline,
// with the inter-scrape gap between the first two <= one scrape interval.
func (b *FreshnessBarrier) IsSatisfied(key SignalKey, samples *SeriesSamples) bool {
	return samples.IsFreshnessEligible(b.TInject, b.Deadline, b.ScrapeInterval)
}

// AllSatisfied reports whether every mandatory series has met K=2.
func (b *FreshnessBarrier) AllSatisfied() bool {
	for _, k := range b.MandatoryKeys {
		if !b.satisfied[k] {
			return false
		}
	}
	return true
}

// MissingMandatory returns the mandatory series that have not satisfied K=2.
func (b *FreshnessBarrier) MissingMandatory() []SignalKey {
	var missing []SignalKey
	for _, k := range b.MandatoryKeys {
		if !b.satisfied[k] {
			missing = append(missing, k)
		}
	}
	return missing
}

// BarrierInfo returns a serializable snapshot of barrier status for the
// manifest and diagnostics.
func (b *FreshnessBarrier) BarrierInfo() BarrierInfo {
	missing := b.MissingMandatory()
	succeeded := len(missing) == 0 && len(b.MandatoryKeys) > 0
	return BarrierInfo{
		TInject:            b.TInject,
		Deadline:           b.Deadline,
		InvestigationEnd:   b.InvestigationEnd,
		ScrapeInterval:     b.ScrapeInterval,
		MandatoryKeys:      b.MandatoryKeys,
		OptionalKeys:       b.OptionalKeys,
		Completed:          b.Completed(),
		Succeeded:          succeeded,
		MissingOrStaleKeys: missing,
	}
}

// Completed reports whether the barrier has reached a terminal state: either
// all mandatory series satisfied, or the deadline passed without full K=2.
func (b *FreshnessBarrier) Completed() bool {
	if b.AllSatisfied() {
		return true
	}
	return !time.Now().Before(b.Deadline)
}

// deadlinePassed reports whether the barrier deadline has been reached
// (inclusive: exactly at the deadline counts as arrived). This uses wall-clock
// time (time.Now()) and is called by Completed(); it is NOT used in the main
// Investigate() timeout path — that path uses barrier.AllSatisfied() only and
// inspects the barrier's Deadline field directly against the window end. The
// wall-clock deadlinePassed check exists as a fallback / diagnostic probe.
//
// Two deadline concepts exist in the codebase:
//   1. The FreshnessBarrier.Deadline field (t_inject + offset), used by
//      AllSatisfied/MissingMandatory and by Completed()'s wall-clock probe.
//   2. time.Now() in deadlinePassed(), which compares against the same field
//      but is only invoked by Completed() in diagnostic/edge contexts, not the
//     main Investigate() barrier-check path.

// BarrierInfo is the serializable freshness-barrier status block included in
// the per-trial telemetry manifest (task §8).
type BarrierInfo struct {
	TInject            time.Time     `json:"t_inject"`
	Deadline           time.Time     `json:"deadline"`
	InvestigationEnd   time.Time     `json:"investigation_end"`
	ScrapeInterval     time.Duration `json:"scrape_interval"`
	MandatoryKeys      []SignalKey   `json:"mandatory_keys"`
	OptionalKeys       []SignalKey   `json:"optional_keys"`
	Completed          bool          `json:"completed"`
	Succeeded          bool          `json:"succeeded"`
	MissingOrStaleKeys []SignalKey   `json:"missing_or_stale_keys"`
}
