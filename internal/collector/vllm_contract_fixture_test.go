// Package collector — real vLLM telemetry contract fixture.
//
// PROVENANCE (read before trusting results from this file):
// The metric names, label sets, and value domains in this fixture are
// derived from vLLM V1's documented metric declarations (see
// docs/TECHNICAL_RESEARCH.md and the vLLM production-metrics documentation),
// NOT observed from a live vLLM endpoint. This fixture validates that
// Fathom's Prometheus client can parse, auto-detect, and scope against the
// wire format real vLLM is documented to expose:
//
//   - model-identity label `model_name` (Fathom's simulator uses `model`)
//   - `engine` index label distinguishing data-parallel replicas of one model
//   - counters exposed with the Prometheus `_total` suffix
//   - `vllm:kv_cache_usage_perc` as a 0.0-1.0 fraction (not 0-100 percent)
//
// It is a parsing/scoping contract test. Running Fathom against an actual
// live vLLM deployment remains open work; results here are
// documentation-derived, not live validation.

package collector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Prometheus HTTP-API v1 response bodies in raw wire format, mirroring what
// a Prometheus fed by a documented vLLM V1 exporter would return. Values are
// (unix_seconds, "value_string") pairs, exactly as Prometheus serializes
// them.

// fixtureInstantNumRequestsRunning is the vector result for an instant
// `vllm:num_requests_running` query (used by model-label detection and
// DiscoverModels). Instant entries carry a singular "value" field, which
// Fathom's Series type intentionally does not decode — the instant path only
// consumes labels (model detection / discovery).
const fixtureInstantNumRequestsRunning = `{
	"status": "success",
	"data": {
		"resultType": "vector",
		"result": [
			{"metric": {"model_name": "llama-3-70b", "engine": "0"}, "value": [1700000000, "12"]},
			{"metric": {"model_name": "llama-3-70b", "engine": "1"}, "value": [1700000000, "9"]},
			{"metric": {"model_name": "mistral-8x7b", "engine": "0"}, "value": [1700000000, "3"]}
		]
	}
}`

// fixtureRangeWaitingLLama is the matrix result for
// `vllm:num_requests_waiting{model_name="llama-3-70b"}`: two data-parallel
// replicas of the same model.
const fixtureRangeWaitingLLama = `{
	"status": "success",
	"data": {
		"resultType": "matrix",
		"result": [
			{"metric": {"model_name": "llama-3-70b", "engine": "0"},
				"values": [[1700000000, "2"], [1700000005, "4"], [1700000010, "7"]]},
			{"metric": {"model_name": "llama-3-70b", "engine": "1"},
				"values": [[1700000000, "3"], [1700000005, "5"], [1700000010, "4"]]}
		]
	}
}`

// fixtureRangeWaitingMistral is the matrix result for
// `vllm:num_requests_waiting{model_name="mistral-8x7b"}`: a distinct model
// that must NOT leak into the llama-scoped result.
const fixtureRangeWaitingMistral = `{
	"status": "success",
	"data": {
		"resultType": "matrix",
		"result": [
			{"metric": {"model_name": "mistral-8x7b", "engine": "0"},
				"values": [[1700000000, "1"], [1700000005, "1"], [1700000010, "2"]]}
		]
	}
}`

// fixtureRangeKVUsage documents the vLLM convention that
// `vllm:kv_cache_usage_perc` is a 0.0-1.0 fraction.
const fixtureRangeKVUsage = `{
	"status": "success",
	"data": {
		"resultType": "matrix",
		"result": [
			{"metric": {"model_name": "llama-3-70b"},
				"values": [[1700000000, "0.85"], [1700000005, "0.93"], [1700000010, "0.91"]]}
		]
	}
}`

// fixtureRangePreemptions is a documented `_total`-suffixed monotonic
// counter: it rises, then goes flat (no new preemptions observed).
const fixtureRangePreemptions = `{
	"status": "success",
	"data": {
		"resultType": "matrix",
		"result": [
			{"metric": {"model_name": "llama-3-70b"},
				"values": [[1700000000, "100"], [1700000005, "104"], [1700000010, "104"]]}
		]
	}
}`

const fixtureEmptyMatrix = `{"status": "success", "data": {"resultType": "matrix", "result": []}}`

// newContractFixtureServer serves the raw fixtures above, routing each range
// query the way Prometheus would: by the model matcher and the metric
// prefix. It records every received range query so tests can assert the
// exact PromQL (and therefore the model-identity label) the client emitted.
func newContractFixtureServer(t *testing.T) (*httptest.Server, func() string) {
	t.Helper()

	var mu sync.Mutex
	var lastRangeQuery string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fixtureInstantNumRequestsRunning))
	})
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		mu.Lock()
		lastRangeQuery = q
		mu.Unlock()

		raw := fixtureEmptyMatrix
		switch {
		case strings.Contains(q, `model_name="llama-3-70b"`):
			switch {
			case strings.HasPrefix(q, "vllm:num_requests_waiting"):
				raw = fixtureRangeWaitingLLama
			case strings.HasPrefix(q, "vllm:kv_cache_usage_perc"):
				raw = fixtureRangeKVUsage
			case strings.HasPrefix(q, "vllm:num_preemptions_total"):
				raw = fixtureRangePreemptions
			}
		case strings.Contains(q, `model_name="mistral-8x7b"`):
			if strings.HasPrefix(q, "vllm:num_requests_waiting") {
				raw = fixtureRangeWaitingMistral
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(raw))
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	// lastQuery returns the most recent range query as received (for
	// asserting the client's emitted PromQL).
	lastQuery := func() string {
		mu.Lock()
		defer mu.Unlock()
		return lastRangeQuery
	}
	return srv, lastQuery
}

// TestContractFixtureModelLabelAutoDetection: against the documented
// `model_name`+`engine` label sets, discovery must find both distinct
// models (replicas of one model deduplicated).
func TestContractFixtureModelLabelAutoDetection(t *testing.T) {
	srv, _ := newContractFixtureServer(t)
	c := NewPromClient(srv.URL)

	models, err := c.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(models) != 2 || models[0] != "llama-3-70b" || models[1] != "mistral-8x7b" {
		t.Fatalf("expected [llama-3-70b mistral-8x7b], got %v", models)
	}
}

// TestContractFixtureScopedQueryEmitsModelName: with a selector, the client
// must auto-detect `model_name` (not the simulator's `model`) and emit a
// range query scoped to the real-vLLM label; both replicas of the model
// must come back.
func TestContractFixtureScopedQueryEmitsModelName(t *testing.T) {
	srv, lastQuery := newContractFixtureServer(t)
	c := NewPromClient(srv.URL)
	c.SetModelSelector("llama-3-70b")

	out, err := c.QueryRange(context.Background(), `vllm:num_requests_waiting`,
		time.Unix(1700000000, 0).UTC(), time.Unix(1700000010, 0).UTC(), 5*time.Second)
	if err != nil {
		t.Fatalf("QueryRange: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected both replicas of the selected model, got %d series", len(out))
	}
	for _, s := range out {
		if s.Metric["model_name"] != "llama-3-70b" {
			t.Fatalf("scoped result leaked another model: %v", s.Metric)
		}
	}
	if q := lastQuery(); q != `vllm:num_requests_waiting{model_name="llama-3-70b"}` {
		t.Errorf("expected auto-detected model_name scoping, got %q", q)
	}
}

// TestContractFixtureSelectedModelFiltering: selecting the other model must
// scope to it exclusively — no cross-model leakage.
func TestContractFixtureSelectedModelFiltering(t *testing.T) {
	srv, lastQuery := newContractFixtureServer(t)
	c := NewPromClient(srv.URL)
	c.SetModelSelector("mistral-8x7b")

	out, err := c.QueryRange(context.Background(), `vllm:num_requests_waiting`,
		time.Unix(1700000000, 0).UTC(), time.Unix(1700000010, 0).UTC(), 5*time.Second)
	if err != nil {
		t.Fatalf("QueryRange: %v", err)
	}
	if len(out) != 1 || out[0].Metric["model_name"] != "mistral-8x7b" {
		t.Fatalf("expected only the selected model's series, got %+v", out)
	}
	if q := lastQuery(); q != `vllm:num_requests_waiting{model_name="mistral-8x7b"}` {
		t.Errorf("expected model_name scoping for mistral, got %q", q)
	}
}

// TestContractFixtureKVGaugeIsFraction: vllm:kv_cache_usage_perc must be
// consumed as a 0.0-1.0 fraction (the engine's 0.90/0.95 thresholds assume
// this domain; a 0-100 exposition would silently saturate every window).
func TestContractFixtureKVGaugeIsFraction(t *testing.T) {
	srv, _ := newContractFixtureServer(t)
	c := NewPromClient(srv.URL)
	c.SetModelSelector("llama-3-70b")

	m, err := c.CollectWindow(context.Background(), []SignalKey{SignalKVCacheUsage},
		time.Unix(1700000000, 0).UTC(), time.Unix(1700000010, 0).UTC(), 5*time.Second)
	if err != nil {
		t.Fatalf("CollectWindow: %v", err)
	}
	series, ok := m[SignalKVCacheUsage]
	if !ok {
		t.Fatal("KV cache series missing from collection result")
	}
	if len(series.Observations) != 3 {
		t.Fatalf("expected 3 observations, got %d", len(series.Observations))
	}
	// Values must be the raw fraction domain, untouched.
	want := []float64{0.85, 0.93, 0.91}
	for i, w := range want {
		if series.Observations[i].Value != w {
			t.Errorf("observation %d: want %v (fraction), got %v", i, w, series.Observations[i].Value)
		}
	}
}

// TestContractFixtureCounterDeltas: a documented _total counter that rises
// then goes flat must produce per-step deltas of +4 then 0 — flat counter
// time must NOT read as a preemption spike.
func TestContractFixtureCounterDeltas(t *testing.T) {
	srv, _ := newContractFixtureServer(t)
	c := NewPromClient(srv.URL)
	c.SetModelSelector("llama-3-70b")

	m, err := c.CollectWindow(context.Background(), []SignalKey{SignalPreemptions},
		time.Unix(1700000000, 0).UTC(), time.Unix(1700000010, 0).UTC(), 5*time.Second)
	if err != nil {
		t.Fatalf("CollectWindow: %v", err)
	}
	series, ok := m[SignalPreemptions]
	if !ok {
		t.Fatal("preemptions series missing from collection result")
	}
	if len(series.Observations) != 2 {
		t.Fatalf("expected 2 per-step delta observations, got %d", len(series.Observations))
	}
	if series.Observations[0].Value != 4 {
		t.Errorf("first delta: want 4, got %v", series.Observations[0].Value)
	}
	if series.Observations[1].Value != 0 {
		t.Errorf("second delta: want 0 (flat counter), got %v", series.Observations[1].Value)
	}
}
