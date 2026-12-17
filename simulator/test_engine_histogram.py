"""Tests for the simulator's cumulative TTFT/TPOT histogram exposition.

Covers the histogram repair requirements:
  1. prometheus_metrics() works with zero completed requests.
  2. Histogram metrics are valid before and after request completion.
  3. Bucket values are cumulative and non-decreasing.
  4. _count and _sum are non-decreasing.
  5. Histogram counts remain correct after more than 500 requests.
  6. Bucket, count, and sum labels match.
  7. TTFT and TPOT observations match the simulator's existing definitions.

Tests drive the real tick() loop (wall-clock, tiny output requests) so the
observations flow through the same completion path the running simulator
uses. No background threads are started here — the engine is ticked
manually for determinism.
"""

import os
import re
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import pytest

from engine import LATENCY_BUCKETS, SimulatedInferenceEngine

TTFT_BASE = "vllm:time_to_first_token_seconds"
TPOT_BASE = "vllm:request_time_per_output_token_seconds"


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def make_engine(engine_version="v0.4.2"):
    """Fresh engine with the same shape as the production ENGINE_CONFIG."""
    return SimulatedInferenceEngine({
        "max_num_seqs": 32,
        "total_kv_blocks": 2000,
        "block_size_tokens": 16,
        "max_model_len": 8192,
        "gpu_memory_utilization": 0.90,
        "engine_version": engine_version,
    })


def drive(engine, condition, max_ticks=20000, tick_sleep=0.0003):
    """Call tick() repeatedly until condition() is true (or budget ends)."""
    for _ in range(max_ticks):
        engine.tick()
        if condition():
            return True
        time.sleep(tick_sleep)
    return condition()


def run_n_requests(engine, n, prompt_tokens=150, max_output_tokens=2,
                   max_ticks=30000):
    """Submit n tiny requests and tick until all have completed."""
    for _ in range(n):
        engine.submit_request(prompt_tokens, max_output_tokens)
    done = drive(
        engine,
        lambda: (
            engine.ttft_histogram.count == n
            and engine.tpot_histogram.count == n
        ),
        max_ticks=max_ticks,
    )
    assert done, (
        f"requests did not finish in {max_ticks} ticks: "
        f"ttft={engine.ttft_histogram.count}/{n} "
        f"tpot={engine.tpot_histogram.count}/{n} "
        f"waiting={len(engine.waiting)} running={len(engine.running)} "
        f"swapped={len(engine.swapped)}"
    )


_LABEL_RE = re.compile(r'(\w+)="([^"]*)"')


def parse_samples(text, family):
    """Parse one exposition metric family into [(labels, value), ...] in
    the order the lines appear."""
    samples = []
    for line in text.splitlines():
        if not (line.startswith(family + "{") or line.startswith(family + " ")):
            continue
        head, _, value = line.rpartition(" ")
        labels = {}
        if "{" in head:
            label_part = head[head.index("{") + 1:head.rindex("}")]
            labels = dict(_LABEL_RE.findall(label_part))
        samples.append((labels, float(value)))
    return samples


def get_value(text, family, le=None):
    """Single-sample lookup: value of `family` (optionally the bucket with
    the given `le` bound)."""
    samples = parse_samples(text, family)
    if le is not None:
        samples = [(l, v) for l, v in samples if l.get("le") == le]
    assert len(samples) == 1, f"expected exactly one {family} sample, got {samples}"
    return samples[0][1]


def assert_histogram_valid(text, base, engine_version="v0.4.2"):
    """Structural validity of one rendered classic histogram."""
    assert f"# TYPE {base} histogram" in text
    buckets = parse_samples(text, base + "_bucket")
    counts = parse_samples(text, base + "_count")
    sums = parse_samples(text, base + "_sum")

    # Exactly one count and one sum sample, with the standard labels.
    assert len(counts) == 1, f"{base}_count: {counts}"
    assert len(sums) == 1, f"{base}_sum: {sums}"
    assert counts[0][0] == {"model": "llama-3-70b", "engine_version": engine_version}
    assert sums[0][0] == {"model": "llama-3-70b", "engine_version": engine_version}

    # Bucket bounds: every configured bound ascending, then +Inf last.
    expected_les = [repr(b) for b in LATENCY_BUCKETS] + ["+Inf"]
    actual_les = [l.get("le") for l, _ in buckets]
    assert actual_les == expected_les, f"{base} bucket bounds: {actual_les}"

    # Cumulative: bucket values non-decreasing, +Inf equals _count.
    values = [v for _, v in buckets]
    assert values == sorted(values), f"{base} buckets not cumulative: {values}"
    assert values[-1] == counts[0][1], (
        f"{base}: +Inf bucket {values[-1]} != count {counts[0][1]}"
    )
    # Every bucket line carries the same labels as count/sum.
    for labels, _ in buckets:
        assert labels["model"] == "llama-3-70b"
        assert labels["engine_version"] == engine_version


# ---------------------------------------------------------------------------
# 1. prometheus_metrics() works with zero completed requests
# ---------------------------------------------------------------------------

def test_metrics_with_no_completed_requests():
    engine = make_engine()
    engine.tick()  # history snapshot exists, nothing ever completed

    text = engine.prometheus_metrics()  # must not raise (used to NameError)

    assert text.endswith("\n")
    for base in (TTFT_BASE, TPOT_BASE):
        assert_histogram_valid(text, base)
        assert get_value(text, base + "_count") == 0.0
        assert get_value(text, base + "_sum") == 0.0
        assert get_value(text, base + "_bucket", le="+Inf") == 0.0
        for bound in LATENCY_BUCKETS:
            assert get_value(text, base + "_bucket", le=repr(bound)) == 0.0


def test_metrics_on_completely_fresh_engine():
    # Even without a single tick (empty history), exposition must work.
    engine = make_engine()
    text = engine.prometheus_metrics()
    for base in (TTFT_BASE, TPOT_BASE):
        assert_histogram_valid(text, base)
        assert get_value(text, base + "_count") == 0.0


# ---------------------------------------------------------------------------
# 2. Histogram metrics are valid before and after request completion
# ---------------------------------------------------------------------------

def test_histogram_valid_before_and_after_completion():
    engine = make_engine()

    before = engine.prometheus_metrics()
    for base in (TTFT_BASE, TPOT_BASE):
        assert_histogram_valid(before, base)
        assert get_value(before, base + "_count") == 0.0

    run_n_requests(engine, 5)

    after = engine.prometheus_metrics()
    for base in (TTFT_BASE, TPOT_BASE):
        assert_histogram_valid(after, base)
        assert get_value(after, base + "_count") == 5.0
        assert get_value(after, base + "_bucket", le="+Inf") == 5.0
        assert get_value(after, base + "_sum") > 0.0


# ---------------------------------------------------------------------------
# 3. Bucket values are cumulative and non-decreasing
# ---------------------------------------------------------------------------

def test_buckets_cumulative_and_non_decreasing_across_scrapes():
    engine = make_engine()
    prev = {base: {} for base in (TTFT_BASE, TPOT_BASE)}

    for batch in range(4):
        run_n_requests(engine, 8)
        text = engine.prometheus_metrics()
        for base in (TTFT_BASE, TPOT_BASE):
            samples = parse_samples(text, base + "_bucket")
            values = [v for _, v in samples]
            # Within one exposition: cumulative (non-decreasing) sequence.
            assert values == sorted(values), f"batch {batch}: {base} {values}"
            # Across expositions: counters never go backwards.
            for labels, value in samples:
                key = labels["le"]
                assert value >= prev[base].get(key, 0.0), (
                    f"batch {batch}: {base}_bucket le={key} decreased "
                    f"{prev[base].get(key)} -> {value}"
                )
                prev[base][key] = value


def test_cumulative_histogram_class_is_cumulative():
    from engine import CumulativeHistogram

    hist = CumulativeHistogram(LATENCY_BUCKETS)
    observations = [10.0, 0.004, 0.005, 0.026, 2.5, 9.9, 10.0, 0.001]
    for value in observations:
        hist.observe(value)
        counts = hist.bucket_counts()
        assert counts == sorted(counts)

    counts = hist.bucket_counts()
    assert counts[-1] == len(observations)  # largest bound catches all
    assert hist.count == len(observations)
    assert hist.sum == pytest.approx(sum(observations))
    # Observations at or below the first bound land in every covering bucket.
    assert counts[0] == sum(1 for v in observations if v <= LATENCY_BUCKETS[0])
    for i in range(1, len(counts)):
        assert counts[i] >= counts[i - 1]


# ---------------------------------------------------------------------------
# 4. _count and _sum are non-decreasing
# ---------------------------------------------------------------------------

def test_count_and_sum_non_decreasing_across_scrapes():
    engine = make_engine()
    prev = {
        TTFT_BASE: {"count": 0.0, "sum": 0.0},
        TPOT_BASE: {"count": 0.0, "sum": 0.0},
    }
    prev_success = 0.0

    # Scrape before any completion, then after each of several batches.
    for batch in range(4):
        if batch:
            run_n_requests(engine, 10)
        text = engine.prometheus_metrics()
        for base in (TTFT_BASE, TPOT_BASE):
            count = get_value(text, base + "_count")
            total = get_value(text, base + "_sum")
            assert count >= prev[base]["count"], f"{base}_count decreased"
            assert total >= prev[base]["sum"], f"{base}_sum decreased"
            prev[base] = {"count": count, "sum": total}
        # The completed-requests counter must also be monotonic.
        success = get_value(text, "vllm:request_success_total")
        assert success >= prev_success, "vllm:request_success_total decreased"
        assert success == float(engine.total_completed)
        prev_success = success


# ---------------------------------------------------------------------------
# 5. Histogram counts remain correct after more than 500 requests
# ---------------------------------------------------------------------------

def test_counts_correct_after_more_than_500_requests():
    engine = make_engine()
    n = 600

    # Track count monotonicity while the run is in flight.
    last_seen = 0.0
    completed_batches = []

    # Drive in chunks so we can sample the exposition mid-run.
    submitted = 0
    while submitted < n:
        chunk = min(150, n - submitted)
        for _ in range(chunk):
            engine.submit_request(150, 2)
        submitted += chunk
        assert drive(
            engine,
            lambda s=submitted: engine.ttft_histogram.count == s,
            max_ticks=30000,
        ), f"chunk stalled at {engine.ttft_histogram.count}/{submitted}"

        text = engine.prometheus_metrics()
        count = get_value(text, TTFT_BASE + "_count")
        assert count >= last_seen, f"ttft _count decreased: {last_seen} -> {count}"
        last_seen = count
        completed_batches.append(count)

    # The bounded history evicted everything past 500...
    assert len(engine.completed) == 500

    # ...but the cumulative histograms remember all 600 observations.
    text = engine.prometheus_metrics()
    for base in (TTFT_BASE, TPOT_BASE):
        assert get_value(text, base + "_count") == float(n)
        assert get_value(text, base + "_bucket", le="+Inf") == float(n)
    # TTFT count progressed monotonically the whole way.
    assert completed_batches == sorted(completed_batches)
    assert completed_batches[-1] == float(n)


# ---------------------------------------------------------------------------
# 6. Bucket, count, and sum labels match
# ---------------------------------------------------------------------------

def test_bucket_count_sum_labels_match():
    engine = make_engine()
    run_n_requests(engine, 5)
    text = engine.prometheus_metrics()

    for base in (TTFT_BASE, TPOT_BASE):
        buckets = parse_samples(text, base + "_bucket")
        counts = parse_samples(text, base + "_count")
        sums = parse_samples(text, base + "_sum")
        assert buckets and counts and sums

        count_labels = counts[0][0]
        sum_labels = sums[0][0]
        # Same label set and values on all three series (le is bucket-only).
        assert set(count_labels) == set(sum_labels)
        assert count_labels == sum_labels
        for labels, _ in buckets:
            assert labels["model"] == count_labels["model"]
            assert labels["engine_version"] == count_labels["engine_version"]
            assert set(labels) == {"le", *count_labels}


def test_labels_track_engine_version():
    # The engine_version label must match the engine's current version.
    engine = make_engine(engine_version="v0.4.3-regressed")
    run_n_requests(engine, 3)
    text = engine.prometheus_metrics()
    for base in (TTFT_BASE, TPOT_BASE):
        assert_histogram_valid(text, base, engine_version="v0.4.3-regressed")


# ---------------------------------------------------------------------------
# 7. TTFT and TPOT match the simulator's existing definitions
# ---------------------------------------------------------------------------

def test_observations_match_existing_definitions():
    engine = make_engine()
    n = 6
    run_n_requests(engine, n, prompt_tokens=200, max_output_tokens=3)

    completed = list(engine.completed)
    assert len(completed) == n  # no eviction yet at this scale

    # Recompute with the exact filters the snapshot P95 path uses.
    expected_ttfts = [r.ttft_seconds for r in completed if r.ttft_seconds > 0]
    expected_tpots = []
    for r in completed:
        if r.finished_at > r.first_token_at > 0:
            gen_time = r.finished_at - r.first_token_at
            if r.generated_tokens > 0 and gen_time > 0:
                expected_tpots.append(gen_time / r.generated_tokens)

    text = engine.prometheus_metrics()

    for base, expected in ((TTFT_BASE, expected_ttfts),
                           (TPOT_BASE, expected_tpots)):
        assert get_value(text, base + "_count") == float(len(expected))
        assert get_value(text, base + "_bucket", le="+Inf") == float(len(expected))
        # Sum accumulates exactly the observed values (same order, same
        # floats the definition produces), rounded to 6dp at exposition.
        assert get_value(text, base + "_sum") == pytest.approx(
            sum(expected), abs=1e-6
        )
        # Every bucket count matches a direct recomputation.
        for bound in LATENCY_BUCKETS:
            expected_bucket = sum(1 for v in expected if v <= bound)
            assert get_value(text, base + "_bucket", le=repr(bound)) == float(expected_bucket)


def test_ttft_tpot_positive_and_plausible():
    engine = make_engine()
    run_n_requests(engine, 4)

    for r in engine.completed:
        # TTFT definition: first_token_at - queued_at (stored on the request).
        assert r.ttft_seconds == pytest.approx(r.first_token_at - r.queued_at)
        assert r.ttft_seconds > 0
        # TPOT definition: decode wall time per generated token.
        gen_time = r.finished_at - r.first_token_at
        tpot = gen_time / r.generated_tokens
        assert tpot > 0
        # Tiny requests may finish all tokens within a single tick, so TPOT
        # has no ITL-derived floor — only positivity is guaranteed.
