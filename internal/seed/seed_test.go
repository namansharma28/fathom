package seed

import (
	"testing"
)

// Test vectors frozen per PHASE_4D_2_3_4_FINAL_DETERMINISM_SPECIFICATION.md
// base_seed=123, schema_version="fathom-seed-v1", varying scenario/stream/trial.
var testVectors = []struct {
	name       string
	baseSeed   int64
	scenarioID string
	streamID   int
	trialIndex int
	want       int64
}{
	{
		"queue_spike, trial 1, stream 1",
		123, "queue_spike", 1, 1,
		1763921174618292310,
	},
	{
		"queue_spike, trial 1, stream 2",
		123, "queue_spike", 2, 1,
		1243859802666610572,
	},
	{
		"queue_spike, trial 1, stream 3",
		123, "queue_spike", 3, 1,
		6446009861144602621,
	},
	{
		"kv_exhaustion, trial 5, stream 2",
		123, "kv_exhaustion", 2, 5,
		9153891767159845080,
	},
	{
		"config_regression, trial 10, stream 3",
		123, "config_regression", 3, 10,
		8621417949105333557,
	},
}

func TestDeriveSeedTestVectors(t *testing.T) {
	for _, v := range testVectors {
		t.Run(v.name, func(t *testing.T) {
			got, err := DeriveSeed(v.baseSeed, v.scenarioID, SchemaVersion, v.streamID, v.trialIndex)
			if err != nil {
				t.Fatalf("DeriveSeed returned error: %v", err)
			}
			if got != v.want {
				t.Fatalf("DeriveSeed() = %d, want %d", got, v.want)
			}
		})
	}
}

func TestCanonicalJSONByteForByte(t *testing.T) {
	p := SeedPayload{
		BaseSeed:      123,
		ScenarioID:    "queue_spike",
		SchemaVersion: SchemaVersion,
		StreamID:      1,
		TrialIndex:    1,
	}
	want := `{"base_seed":123,"scenario_id":"queue_spike","schema_version":"fathom-seed-v1","stream_id":1,"trial_index":1}`

	got, err := p.Canonical()
	if err != nil {
		t.Fatalf("Canonical() returned error: %v", err)
	}
	if got != want {
		t.Fatalf("Canonical() = %q, want %q", got, want)
	}
}

func TestM63Value(t *testing.T) {
	want := int64(9223372036854775807)
	if m63 != want {
		t.Fatalf("m63 = %d, want %d", m63, want)
	}
}

func TestSchemaVersionConstant(t *testing.T) {
	if SchemaVersion != "fathom-seed-v1" {
		t.Fatalf("SchemaVersion = %q, want %q", SchemaVersion, "fathom-seed-v1")
	}
}
