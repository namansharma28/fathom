// Package seed implements the canonical SHA-256 seed derivation specified in
// PHASE_4D_2_3_4_FINAL_DETERMINISM_SPECIFICATION.md.
//
// The derivation is:
//
//	canonical = json.dumps({"base_seed":B,"scenario_id":S,"schema_version":V,"stream_id":T,"trial_index":I},
//	                      sort_keys=True, separators=(",",":"))
//	digest_bytes = hashlib.sha256(canonical.encode("utf-8")).digest()
//	raw_uint64 = int.from_bytes(digest_bytes[:8], byteorder="big", signed=False)
//	derived_seed = raw_uint64 % (2**63 - 1)   # M_63 = 9223372036854775807
//
// Go's json.Marshal serializes struct fields in declaration order. The
// SeedPayload field order below (base_seed, scenario_id, schema_version,
// stream_id, trial_index) is alphabetical and must be preserved to match
// Python's sort_keys=True output byte-for-byte.
package seed

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// M63 is the Mersenne prime M_63 = 2^63 - 1 = 9223372036854775807.
// Written as an untyped literal constant to avoid the typed-shift overflow
// hazard of `int64(1)<<63 - 1` (Section 7.4 of the specification).
const m63 = 9223372036854775807

// SchemaVersion is the frozen schema version string used in all seed payloads.
const SchemaVersion = "fathom-seed-v1"

// SeedPayload is the canonical seed derivation input. Field order must be
// preserved: json.Marshal emits fields in declaration order, and this order
// must match Python's json.dumps(..., sort_keys=True) output byte-for-byte.
type SeedPayload struct {
	BaseSeed      int64  `json:"base_seed"`
	ScenarioID    string `json:"scenario_id"`
	SchemaVersion string `json:"schema_version"`
	StreamID      int    `json:"stream_id"`
	TrialIndex    int    `json:"trial_index"`
}

// Canonical returns the canonical JSON serialization of the payload: compact
// separators, sorted (declaration-order) fields, no whitespace.
func (p SeedPayload) Canonical() (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("canonical_json_serialization_failed: %w", err)
	}
	return string(b), nil
}

// Derive computes the derived seed from the payload: SHA-256 over the
// canonical JSON, first 8 bytes as big-endian uint64, reduced modulo M_63.
func (p SeedPayload) Derive() (int64, error) {
	canonical, err := p.Canonical()
	if err != nil {
		return 0, err
	}
	sum := sha256.Sum256([]byte(canonical))
	rawUint64 := uint64(sum[0])<<56 | uint64(sum[1])<<48 | uint64(sum[2])<<40 | uint64(sum[3])<<32 |
		uint64(sum[4])<<24 | uint64(sum[5])<<16 | uint64(sum[6])<<8 | uint64(sum[7])
	derived := rawUint64 % uint64(m63)
	return int64(derived), nil
}

// DeriveSeed derives a seed from individual components.
func DeriveSeed(baseSeed int64, scenarioID, schemaVersion string, streamID, trialIndex int) (int64, error) {
	p := SeedPayload{
		BaseSeed:      baseSeed,
		ScenarioID:    scenarioID,
		SchemaVersion: schemaVersion,
		StreamID:      streamID,
		TrialIndex:    trialIndex,
	}
	return p.Derive()
}