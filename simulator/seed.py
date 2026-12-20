"""
Canonical seed derivation module for fathom simulator.

Implements the exact algorithm from PHASE_4D_2_3.4 specification:
  canonical = json.dumps({"base_seed":B,"scenario_id":S,"schema_version":V,"stream_id":T,"trial_index":I},
                         sort_keys=True, separators=(",",":"))
  digest_bytes = hashlib.sha256(canonical.encode("utf-8")).digest()
  raw_uint64 = int.from_bytes(digest_bytes[:8], byteorder="big", signed=False)
  derived_seed = raw_uint64 % (2**63 - 1)   # M_63 = 9223372036854775807
"""

import hashlib
import json

M_63 = 2**63 - 1  # 9223372036854775807


def derive_seed(base_seed: int, scenario_id: str, schema_version: str,
                stream_id: int, trial_index: int) -> int:
    """
    Derive a canonical seed from the given components.

    Algorithm:
    1. Construct payload dict with fields: base_seed, scenario_id, schema_version, stream_id, trial_index
    2. Serialize to canonical JSON using json.dumps with sort_keys=True and separators=(",",":")
    3. Compute SHA-256 digest of the canonical JSON string (UTF-8 encoded)
    4. Take first 8 bytes of digest as big-endian unsigned 64-bit integer
    5. Reduce modulo M_63 (2^63 - 1)
    6. Return non-negative signed 64-bit seed value

    The result is guaranteed to be in [0, M_63] and fits in a signed int64.
    """
    payload = {
        "base_seed": base_seed,
        "scenario_id": scenario_id,
        "schema_version": schema_version,
        "stream_id": stream_id,
        "trial_index": trial_index,
    }

    # Canonical JSON: sorted keys, compact separators
    canonical = json.dumps(payload, sort_keys=True, separators=(",", ":"))

    # SHA-256 digest
    digest_bytes = hashlib.sha256(canonical.encode("utf-8")).digest()

    # First 8 bytes as big-endian unsigned uint64
    raw_uint64 = int.from_bytes(digest_bytes[:8], byteorder="big", signed=False)

    # Modulo M_63
    derived_seed = raw_uint64 % M_63

    return derived_seed


def python_canonical(base_seed: int, scenario_id: str, schema_version: str,
                     stream_id: int, trial_index: int) -> str:
    """
    Return the canonical JSON string for verification purposes.
    Must produce byte-for-byte identical output to Go's goCanonical().
    """
    payload = {
        "base_seed": base_seed,
        "scenario_id": scenario_id,
        "schema_version": schema_version,
        "stream_id": stream_id,
        "trial_index": trial_index,
    }
    return json.dumps(payload, sort_keys=True, separators=(",", ":"))


# Frozen test vectors (base_seed=123, schema_version="fathom-seed-v1",
# varying scenario_id, stream_id, trial_index)
# Vector 1: queue_spike, trial_index=1, stream_id=1 -> 1763921174618292310
# Vector 2: kv_exhaustion, trial_index=5, stream_id=2 -> 9153891767159845080
# Vector 3: config_regression, trial_index=10, stream_id=3 -> 8621417949105333557

# Precomputed verification vectors (all five frozen vectors from the spec)
# (base_seed, scenario_id, schema_version, stream_id, trial_index, expected_seed)
_TEST_VECTORS = [
    # Section 1.2 example manifest vectors:
    (123, "queue_spike", "fathom-seed-v1", 1, 1, 1763921174618292310),
    (123, "queue_spike", "fathom-seed-v1", 2, 1, 1243859802666610572),
    (123, "queue_spike", "fathom-seed-v1", 3, 1, 6446009861144602621),
    # Section 1.3 independent test vectors:
    (123, "kv_exhaustion", "fathom-seed-v1", 2, 5, 9153891767159845080),
    (123, "config_regression", "fathom-seed-v1", 3, 10, 8621417949105333557),
]


def verify_test_vectors() -> bool:
    """Verify all frozen test vectors produce the expected derived seeds."""
    all_pass = True
    for base_seed, scenario_id, schema_version, stream_id, trial_index, expected in _TEST_VECTORS:
        derived = derive_seed(base_seed, scenario_id, schema_version, stream_id, trial_index)
        if derived != expected:
            print(f"FAIL: base_seed={base_seed}, scenario_id={scenario_id}, "
                  f"stream_id={stream_id}, trial_index={trial_index}")
            print(f"  Expected: {expected}")
            print(f"  Got:      {derived}")
            all_pass = False
        else:
            print(f"PASS: base_seed={base_seed}, scenario_id={scenario_id}, "
                  f"stream_id={stream_id}, trial_index={trial_index} -> {derived}")
    return all_pass


if __name__ == "__main__":
    import sys
    success = verify_test_vectors()
    if success:
        print("\nAll test vectors passed!")
    else:
        print("\nSome test vectors FAILED!")
        sys.exit(1)