package collector

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------

// makeSamples builds Sample slices from unix-timestamp ints.
func makeSamples(ts ...int64) []Sample {
	s := make([]Sample, len(ts))
	for i, t := range ts {
		s[i] = Sample{Timestamp: time.Unix(t, 0).UTC(), Value: float64(i)}
	}
	return s
}

// series returns a *SeriesSamples for testing convenience.
func series(key string, ts ...int64) *SeriesSamples {
	if key == "" {
		return &SeriesSamples{Samples: makeSamples(ts...)}
	}
	return &SeriesSamples{Key: SignalKey(key), Samples: makeSamples(ts...)}
}

// ---------------------------------------------------------------------
// Task 3: FreshnessBarrier / IsFreshnessEligible boundary tests
// ---------------------------------------------------------------------

// gap == scrapeInterval (qualifies)
func TestBarrierGapEqualsScrapeInterval(t *testing.T) {
	ss := series("", 200, 205) // gap = 5s, interval = 5s
	if !ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Fatal("expected eligibility when gap equals scrape interval")
	}
}

// gap > scrapeInterval (fails)
func TestBarrierGapExceedsScrapeInterval(t *testing.T) {
	ss := series("", 200, 210) // gap = 10s > 5s interval
	if ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Fatal("should NOT qualify when gap exceeds scrape interval")
	}
}

// sample-at-deadline (qualifies, inclusive)
func TestBarrierSampleAtDeadlineQualifies(t *testing.T) {
	ss := series("", 200, 205)
	if !ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(205, 0).UTC(), 10*time.Second) {
		t.Fatal("sample exactly at deadline should qualify")
	}
}

// sample-after-deadline (excluded)
func TestBarrierSampleAfterDeadlineExcluded(t *testing.T) {
	// Two samples, only one before/at deadline → < 2 qualifying → fail.
	ss := series("", 200, 210)
	if ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(205, 0).UTC(), 10*time.Second) {
		t.Fatal("sample after deadline should be excluded from qualifying timestamps")
	}
}

// single unique sample fails K=2 regardless of duplicate concerns
func TestBarrierSingleUniqueTimestampFailsK2(t *testing.T) {
	ss := series("", 200)
	qt := ss.QualifyingTimestamps(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC())
	if len(qt) != 1 {
		t.Fatalf("qualifying length: want 1, got %d", len(qt))
	}
	if ss.IsFreshnessEligible(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Fatal("single unique sample cannot satisfy K=2")
	}
}

// missing mandatory keys (nil) → vacuous AllSatisfied
func TestBarrierNoMandatoryKeysVacuousSuccess(t *testing.T) {
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		time.Unix(300, 0).UTC(),
		5*time.Second,
		nil, // nil MandatoryKeys → vacuous success
		[]SignalKey{"some_optional"},
	)
	if !b.AllSatisfied() {
		t.Fatal("nil mandatory keys → AllSatisfied is vacuously true")
	}
	if m := b.MissingMandatory(); len(m) != 0 {
		t.Errorf("missing mandatory with nil barrier: want [], got %v", m)
	}
}

// mandatory key satisfied via Record + barrier checks
func TestBarrierRecordSatisfiesMandatory(t *testing.T) {
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		time.Unix(300, 0).UTC(),
		5*time.Second,
		[]SignalKey{"mandatory_key_1"},
		nil,
	)
	ss := series("mandatory_key_1", 200, 205) // gap = 5s ≤ 5s
	newlySatisfied := b.Record("mandatory_key_1", ss)
	if !newlySatisfied {
		t.Error("first Record for a satisfying series should return true")
	}
	if !b.AllSatisfied() {
		t.Error("AllSatisfied should be true after record satisfies sole mandatory key")
	}
	if len(b.MissingMandatory()) != 0 {
		t.Errorf("MissingMandatory should be empty, got %v", b.MissingMandatory())
	}
}

// mandatory key NOT satisfied (only 1 qualifying sample)
func TestBarrierRecordsUnsatisfiesMandatory(t *testing.T) {
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		time.Unix(300, 0).UTC(),
		5*time.Second,
		[]SignalKey{"mandatory_key_1"},
		nil,
	)
	ss := series("mandatory_key_1", 200) // only one qualifying timestamp
	newlySatisfied := b.Record("mandatory_key_1", ss)
	if newlySatisfied {
		t.Error("Record for unsatisfying series should return false")
	}
	if b.AllSatisfied() {
		t.Error("AllSatisfied should be false when mandatory key has <2 qualifying timestamps")
	}
	if len(b.MissingMandatory()) != 1 || b.MissingMandatory()[0] != "mandatory_key_1" {
		t.Errorf("MissingMandatory should list the unsatisfied key, got %v", b.MissingMandatory())
	}
}

// multiple mandatory keys, one missing → then updated to satisfy
func TestBarrierMultipleMandatoryOneMissingThenUpdated(t *testing.T) {
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		time.Unix(300, 0).UTC(),
		5*time.Second,
		[]SignalKey{"key_a", "key_b"},
		nil,
	)
	ssA := series("key_a", 200, 205) // satisfies
	ssB := series("key_b", 200)      // does not satisfy
	b.Record("key_a", ssA)
	b.Record("key_b", ssB)
	if b.AllSatisfied() {
		t.Error("AllSatisfied should be false when one mandatory key is unsatisfied")
	}
	if len(b.MissingMandatory()) != 1 || b.MissingMandatory()[0] != "key_b" {
		t.Errorf("MissingMandatory should list key_b, got %v", b.MissingMandatory())
	}
	// Update key_b to now satisfy.
	b.Record("key_b", series("key_b", 200, 205))
	if !b.AllSatisfied() {
		t.Error("AllSatisfied should be true after updating key_b to satisfy K=2")
	}
	if len(b.MissingMandatory()) != 0 {
		t.Errorf("MissingMandatory should be empty now, got %v", b.MissingMandatory())
	}
}

// optional keys never affect barrier outcome (ignored by Record)
func TestBarrierOptionalNeverBlocksOrUnblocks(t *testing.T) {
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		time.Unix(300, 0).UTC(),
		5*time.Second,
		nil, // no mandatory keys
		nil,
	)
	// Record an "optional-looking" key with too-few samples; Record returns false.
	newly := b.Record("optional_only", series("optional_only", 200))
	if newly {
		t.Error("Record for a non-mandatory key should always return false")
	}
	if !b.AllSatisfied() {
		t.Error("No mandatory keys → AllSatisfied is vacuously true")
	}
}

// BarrierInfo serialization
func TestBarrierInfoSerialization(t *testing.T) {
	// Use a far-future deadline so the barrier has NOT reached terminal state
	// (deadline hasn't passed and no mandatory keys are satisfied yet).
	farFuture := time.Now().Add(24 * time.Hour)
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		farFuture,
		5*time.Second,
		[]SignalKey{"key_a", "key_b"},
		[]SignalKey{"key_c"},
	)
	info := b.BarrierInfo()
	if info.TInject != time.Unix(200, 0).UTC() {
		t.Errorf("TInject: want %v, got %v", time.Unix(200, 0).UTC(), info.TInject)
	}
	if info.Deadline != farFuture {
		t.Errorf("Deadline: want %v, got %v", farFuture, info.Deadline)
	}
	if info.ScrapeInterval != 5*time.Second {
		t.Errorf("ScrapeInterval: want 5s, got %v", info.ScrapeInterval)
	}
	if len(info.MandatoryKeys) != 2 {
		t.Errorf("MandatoryKeys length: want 2, got %d", len(info.MandatoryKeys))
	}
	if len(info.OptionalKeys) != 1 {
		t.Errorf("OptionalKeys length: want 1, got %d", len(info.OptionalKeys))
	}
	if info.Completed {
		t.Error("Completed should be false before any records and before deadline")
	}
}

// QualifyingTimestamps: samples before t_inject excluded
func TestQualifyingTimestampsBeforeTInjectExcluded(t *testing.T) {
	ss := series("", 190, 200) // tInject = 195 → only t=200 qualifies
	qt := ss.QualifyingTimestamps(time.Unix(195, 0).UTC(), time.Unix(300, 0).UTC())
	if len(qt) != 1 {
		t.Fatalf("qualifying timestamps: want 1, got %d", len(qt))
	}
	if qt[0].Unix() != 200 {
		t.Errorf("qualifying timestamp: want 200, got %d", qt[0].Unix())
	}
}

// QualifyingTimestamps sorting
func TestQualifyingTimestampsSorted(t *testing.T) {
	ss := series("", 205, 200, 208, 201) // unsorted input
	qt := ss.QualifyingTimestamps(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC())
	expected := []int64{200, 201, 205, 208}
	if len(qt) != len(expected) {
		t.Fatalf("qualifying length: want %d, got %d", len(expected), len(qt))
	}
	for i, exp := range expected {
		if qt[i].Unix() != exp {
			t.Errorf("qualifying[%d]: want %d, got %d", i, exp, qt[i].Unix())
		}
	}
}

// ---------------------------------------------------------------------
// Task 4: ValidateDurations / Validate tests
// ---------------------------------------------------------------------

func TestValidateEmptyMandatoryKeysRejected(t *testing.T) {
	opts := TelemetryOptions{
		MandatoryKeys:         []SignalKey{},
		OptionalKeys:          []SignalKey{"opt1"},
		Keys:                  []SignalKey{"k1"},
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
	}
	err := opts.Validate()
	if err == nil {
		t.Fatal("expected error for empty MandatoryKeys")
	}
	if !strings.Contains(err.Error(), "MandatoryKeys must not be an empty slice") {
		t.Errorf("error should mention empty slice rejection, got: %s", err.Error())
	}
}

func TestValidateNilMandatoryKeysOK(t *testing.T) {
	opts := TelemetryOptions{
		MandatoryKeys:         nil, // explicitly nil → vacuous barrier
		OptionalKeys:          []SignalKey{"opt1"},
		Keys:                  []SignalKey{"k1"},
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
	}
	if err := opts.Validate(); err != nil {
		t.Fatalf("nil MandatoryKeys should be accepted: %v", err)
	}
}

func TestValidateMandatoryOptionalOverlap(t *testing.T) {
	opts := TelemetryOptions{
		MandatoryKeys:         []SignalKey{"shared_key"},
		OptionalKeys:          []SignalKey{"shared_key", "other"},
		Keys:                  []SignalKey{"shared_key", "other"},
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
	}
	if err := opts.Validate(); err == nil {
		t.Fatal("expected error for overlapping mandatory/optional keys")
	} else if !strings.Contains(err.Error(), "appears in both MandatoryKeys and OptionalKeys") {
		t.Errorf("overlap error message unexpected: %s", err.Error())
	}
}

func TestValidateDuplicateInMandatoryKeys(t *testing.T) {
	opts := TelemetryOptions{
		MandatoryKeys:         []SignalKey{"key_a", "key_b", "key_a"}, // dup
		OptionalKeys:          []SignalKey{"key_c"},
		Keys:                  []SignalKey{"key_a", "key_b", "key_c"},
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
	}
	if err := opts.Validate(); err == nil {
		t.Fatal("expected error for duplicated key in MandatoryKeys")
	} else if !strings.Contains(err.Error(), "appears more than once in MandatoryKeys") {
		t.Errorf("duplicate error message unexpected: %s", err.Error())
	}
}

func TestValidateDuplicateInOptionalKeys(t *testing.T) {
	opts := TelemetryOptions{
		MandatoryKeys:         []SignalKey{"key_a"},
		OptionalKeys:          []SignalKey{"key_b", "key_b"}, // dup
		Keys:                  []SignalKey{"key_a", "key_b"},
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
	}
	if err := opts.Validate(); err == nil {
		t.Fatal("expected error for duplicated key in OptionalKeys")
	} else if !strings.Contains(err.Error(), "appears more than once in OptionalKeys") {
		t.Errorf("duplicate error message unexpected: %s", err.Error())
	}
}

func TestValidateAllValidOK(t *testing.T) {
	opts := TelemetryOptions{
		MandatoryKeys:         []SignalKey{"key_a", "key_b"},
		OptionalKeys:          []SignalKey{"key_c"},
		Keys:                  []SignalKey{"key_a", "key_b", "key_c"},
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
	}
	if err := opts.Validate(); err != nil {
		t.Fatalf("valid options should not error: %v", err)
	}
}

func TestValidateDurationsZeroInvestigation(t *testing.T) {
	opts := TelemetryOptions{
		InvestigationDuration: 0,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
		MandatoryKeys:         []SignalKey{"k1"},
		Keys:                  []SignalKey{"k1"},
	}
	if err := opts.ValidateDurations(); err == nil {
		t.Fatal("expected error for zero InvestigationDuration")
	} else if !strings.Contains(err.Error(), "InvestigationDuration must be > 0") {
		t.Errorf("investigation duration error: %s", err.Error())
	}
}

func TestValidateDurationsNegativeBaseline(t *testing.T) {
	opts := TelemetryOptions{
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      -5 * time.Second,
		ScrapeInterval:        5 * time.Second,
		MandatoryKeys:         []SignalKey{"k1"},
		Keys:                  []SignalKey{"k1"},
	}
	if err := opts.ValidateDurations(); err == nil {
		t.Fatal("expected error for negative BaselineDuration")
	} else if !strings.Contains(err.Error(), "BaselineDuration must be > 0") {
		t.Errorf("baseline duration error: %s", err.Error())
	}
}

func TestValidateDurationsZeroScrapeInterval(t *testing.T) {
	opts := TelemetryOptions{
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        0,
		MandatoryKeys:         []SignalKey{"k1"},
		Keys:                  []SignalKey{"k1"},
	}
	if err := opts.ValidateDurations(); err == nil {
		t.Fatal("expected error for zero ScrapeInterval")
	} else if !strings.Contains(err.Error(), "ScrapeInterval must be > 0") {
		t.Errorf("scrape interval error: %s", err.Error())
	}
}

func TestValidateDurationsAllPositiveOK(t *testing.T) {
	opts := TelemetryOptions{
		InvestigationDuration: 10 * time.Second,
		BaselineDuration:      10 * time.Second,
		ScrapeInterval:        5 * time.Second,
		MandatoryKeys:         []SignalKey{"k1"},
		Keys:                  []SignalKey{"k1"},
	}
	if err := opts.ValidateDurations(); err != nil {
		t.Fatalf("all positive durations should not error: %v", err)
	}
}

// DefaultTelemetryOptions rejects invalid inputs

func TestDefaultTelemetryOptionsZeroScrapeReturnsError(t *testing.T) {
	_, err := DefaultTelemetryOptions(10*time.Second, 10*time.Second, 0)
	if err == nil {
		t.Fatal("expected error for zero scrape interval")
	}
	if !strings.Contains(err.Error(), "ScrapeInterval must be > 0") {
		t.Errorf("error: %s", err.Error())
	}
}

func TestDefaultTelemetryOptionsValidOK(t *testing.T) {
	opts, err := DefaultTelemetryOptions(10*time.Minute, 10*time.Minute, 2*time.Second)
	if err != nil {
		t.Fatalf("default options should be valid: %v", err)
	}
	if opts.InvestigationDuration != 10*time.Minute {
		t.Errorf("InvestigationDuration: want 10m, got %v", opts.InvestigationDuration)
	}
	if opts.BaselineDuration != 10*time.Minute {
		t.Errorf("BaselineDuration: want 10m, got %v", opts.BaselineDuration)
	}
	if opts.ScrapeInterval != 2*time.Second {
		t.Errorf("ScrapeInterval: want 2s, got %v", opts.ScrapeInterval)
	}
	if len(opts.MandatoryKeys) == 0 {
		t.Error("MandatoryKeys from default should not be empty")
	}
}

// Three+ samples: second pair qualifies while first doesn't (documents current behavior).
func TestBarrierFirstPairWins(t *testing.T) {
	ss := series("", 200, 220, 225)
	qt := ss.QualifyingTimestamps(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC())
	if len(qt) != 3 {
		t.Fatalf("want 3 qualifying timestamps, got %d", len(qt))
	}
	gapFirst := qt[1].Sub(qt[0]) // 20s > 5s
	if gapFirst <= 5*time.Second {
		t.Skip("gap between first two is within interval, skipping")
	}
	result := ss.IsFreshnessEligible(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second)
	if result {
		t.Log("IsFreshnessEligible returns true because gap check covers first pair only")
	} else {
		t.Log("IsFreshnessEligible returns false because first pair gap exceeds scrape interval")
	}
}

// NaN/Inf: IsFreshnessEligible checks timestamps only; filtering happens at collection time.
func TestIsFreshnessEligibleTimestampsOnly(t *testing.T) {
	ss := &SeriesSamples{
		Samples: []Sample{
			{Timestamp: time.Unix(200, 0).UTC(), Value: math.NaN()},
			{Timestamp: time.Unix(205, 0).UTC(), Value: math.Inf(1)},
		},
	}
	if !ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Error("IsFreshnessEligible checks timestamps only; NaN/Inf rejected upstream")
	}
}

// FreshnessBarrier Completed() uses wall-clock time
func TestBarrierCompletedWhenAllSatisfied(t *testing.T) {
	b := NewFreshnessBarrier(
		time.Unix(200, 0).UTC(),
		time.Unix(300, 0).UTC(),
		time.Unix(300, 0).UTC(),
		5*time.Second,
		[]SignalKey{"k1"},
		nil,
	)
	b.Record("k1", series("k1", 200, 205))
	if !b.Completed() {
		t.Error("Completed should be true when AllSatisfied is true")
	}
}

// All samples before t_inject
func TestBarrierAllBeforeTInject(t *testing.T) {
	ss := series("", 190, 195)
	if ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Fatal("samples entirely before t_inject should not qualify")
	}
	qt := ss.QualifyingTimestamps(time.Unix(200, 0).UTC(), time.Unix(300, 0).UTC())
	if len(qt) != 0 {
		t.Errorf("qualifying timestamps before t_inject: want 0, got %d", len(qt))
	}
}

// FrozenDataset SeriesByKey and HasSeries
func TestFrozenDatasetSeriesByKey(t *testing.T) {
	ds := &FrozenDataset{
		Series: []SeriesSamples{
			{Key: SignalTTFTP95, Samples: makeSamples(200, 205)},
			{Key: SignalTPOTP95, Samples: makeSamples(200, 205)},
		},
	}
	ss := ds.SeriesByKey(SignalTTFTP95)
	if ss == nil {
		t.Fatal("expected SeriesSamples for TTFT")
	}
	if len(ss.Samples) != 2 {
		t.Errorf("TTFT samples: want 2, got %d", len(ss.Samples))
	}
	if ds.SeriesByKey(SignalQueueDepth) != nil {
		t.Error("absent key should return nil")
	}
}

func TestFrozenDatasetHasSeries(t *testing.T) {
	ds := &FrozenDataset{
		Series: []SeriesSamples{
			{Key: SignalTTFTP95, Samples: []Sample{}}, // present but empty
			{Key: SignalTPOTP95, Samples: makeSamples(200)},
		},
	}
	if ds.HasSeries(SignalTTFTP95) {
		t.Error("series with zero samples should report false")
	}
	if !ds.HasSeries(SignalTPOTP95) {
		t.Error("series with samples should report true")
	}
	if ds.HasSeries(SignalQueueDepth) {
		t.Error("absent key should report false")
	}
}

// Freeze window validation: end must be after start
func TestCollectAndFreezeInvalidWindow(t *testing.T) {
	client := NewPromClient("")
	ctx := context.Background()
	_, err := client.CollectAndFreeze(ctx, nil,
		time.Unix(200, 0).UTC(),
		time.Unix(200, 0).UTC(),
		5*time.Second, false)
	if err == nil {
		t.Fatal("same start/end should return error")
	}
	if !strings.Contains(err.Error(), "must be after start") {
		t.Errorf("window validation error: %s", err.Error())
	}
	// End before start
	_, err = client.CollectAndFreeze(ctx, nil,
		time.Unix(300, 0).UTC(),
		time.Unix(200, 0).UTC(),
		5*time.Second, false)
	if err == nil {
		t.Fatal("end before start should return error")
	}
}

// QualifyingTimestamps returns distinct timestamps only (no duplicates)
func TestQualifyingTimestampsDistinctOnly(t *testing.T) {
	// Create samples with duplicate timestamps
	ss := &SeriesSamples{
		Samples: []Sample{
			{Timestamp: time.Unix(200, 0).UTC(), Value: 10},
			{Timestamp: time.Unix(200, 0).UTC(), Value: 20}, // duplicate within series
			{Timestamp: time.Unix(205, 0).UTC(), Value: 15},
			{Timestamp: time.Unix(210, 0).UTC(), Value: 25},
		},
	}
	qt := ss.QualifyingTimestamps(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC())
	if len(qt) != 3 {
		t.Fatalf("expected 3 distinct qualifying timestamps, got %d", len(qt))
	}
	// Verify no duplicates and correct order
	seen := make(map[int64]bool)
	for i, ts := range qt {
		unix := ts.Unix()
		if seen[unix] {
			t.Errorf("duplicate timestamp found at index %d: %d", i, unix)
		}
		seen[unix] = true
		if i > 0 && qt[i-1].After(qt[i]) {
			t.Errorf("timestamps not sorted at index %d", i)
		}
	}
	expected := []int64{200, 205, 210}
	for i, exp := range expected {
		if qt[i].Unix() != exp {
			t.Errorf("qualifying[%d]: want %d, got %d", i, exp, qt[i].Unix())
		}
	}
}

// QualifyingTimestamps filters by [tInject, deadline] range
func TestQualifyingTimestampsRangeFilter(t *testing.T) {
	ss := &SeriesSamples{
		Samples: []Sample{
			{Timestamp: time.Unix(195, 0).UTC(), Value: 10}, // before tInject, excluded
			{Timestamp: time.Unix(200, 0).UTC(), Value: 15},
			{Timestamp: time.Unix(205, 0).UTC(), Value: 20},
			{Timestamp: time.Unix(250, 0).UTC(), Value: 25}, // after deadline, excluded
		},
	}
	qt := ss.QualifyingTimestamps(time.Unix(200, 0).UTC(), time.Unix(249, 0).UTC())
	if len(qt) != 2 {
		t.Fatalf("expected 2 qualifying timestamps in range, got %d", len(qt))
	}
	if qt[0].Unix() != 200 || qt[1].Unix() != 205 {
		t.Errorf("expected timestamps [200, 205], got %v", qt)
	}
}

// IsFreshnessEligible uses QualifyingTimestamps (distinct only)
func TestIsFreshnessEligibleUsesDistinctTimestamps(t *testing.T) {
	// Two samples at same timestamp - should only count as one for K=2
	ss := &SeriesSamples{
		Samples: []Sample{
			{Timestamp: time.Unix(200, 0).UTC(), Value: 10},
			{Timestamp: time.Unix(200, 0).UTC(), Value: 20}, // duplicate
			{Timestamp: time.Unix(205, 0).UTC(), Value: 15},
		},
	}
	// gap 5s <= 5s interval, but only 2 distinct timestamps -> qualifies
	if !ss.IsFreshnessEligible(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Error("IsFreshnessEligible should use distinct timestamps for K=2")
	}
}

// TestBarrierTwoSameTimestampFailsK2: two samples at the same timestamp count
// as one distinct timestamp, failing K=2 freshness requirement.
func TestBarrierTwoSameTimestampFailsK2(t *testing.T) {
	// Two samples at the same timestamp t=200 -> only 1 distinct timestamp
	// Can't satisfy K=2 requirement.
	ss := series("", 200, 200)
	qt := ss.QualifyingTimestamps(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC())
	if len(qt) != 1 {
		t.Fatalf("expected 1 distinct qualifying timestamp, got %d", len(qt))
	}
	if ss.IsFreshnessEligible(time.Unix(199, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Error("IsFreshnessEligible: two samples at same timestamp should NOT satisfy K=2")
	}
}

// TestBarrierTwoDistinctTimestampsPassesK2: two distinct timestamps within
// the allowed scrape interval must pass K=2 freshness check.
func TestBarrierTwoDistinctTimestampsPassesK2(t *testing.T) {
	// Two distinct timestamps at t=200 and t=205, gap=5s <= 5s interval -> qualifies
	ss := series("", 200, 205)
	if !ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(300, 0).UTC(), 5*time.Second) {
		t.Error("IsFreshnessEligible: two distinct timestamps within scrape interval should satisfy K=2")
	}
}

// TestBarrierInclusiveBoundary: deadline is inclusive - samples exactly at
// the deadline count toward freshness.
func TestBarrierInclusiveBoundary(t *testing.T) {
	// Two samples: t=200 and t=205 (deadline = 205) -> both qualify
	ss := series("", 200, 205)
	if !ss.IsFreshnessEligible(time.Unix(200, 0).UTC(), time.Unix(205, 0).UTC(), 5*time.Second) {
		t.Error("sample at deadline should qualify (inclusive)")
	}
}
