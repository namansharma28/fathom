package collector

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// promStub is a Prometheus HTTP API v1 stub that serves BOTH endpoints Fathom
// uses: the instant /api/v1/query (used by DiscoverModels and by model-label
// detection) and the range /api/v1/query_range (used by collection). It
// records the exact scoped range query it receives so tests can assert the
// PromQL the client emitted — i.e. which model-identity label it targeted.
type promStub struct {
	srv     *httptest.Server
	mu      sync.Mutex
	lastQ   string // last /api/v1/query_range `query` param, as scoped by the client
	queries []string
}

// newPromStub builds a stub. discoverySeries is returned for every instant
// query (vllm:num_requests_running); rangeHandler computes the matrix result
// for a given scoped range query (receiving the query string verbatim).
func newPromStub(t *testing.T, discovery []Series, rangeHandler func(scopedQuery string) []Series) *promStub {
	t.Helper()
	st := &promStub{}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/query", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "vector",
				"result":     discovery,
			},
		})
	})
	mux.HandleFunc("/api/v1/query_range", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		st.mu.Lock()
		st.lastQ = q
		st.queries = append(st.queries, q)
		st.mu.Unlock()

		var series []Series
		if rangeHandler != nil {
			series = rangeHandler(q)
		}
		if series == nil {
			series = []Series{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data": map[string]interface{}{
				"resultType": "matrix",
				"result":     series,
			},
		})
	})
	st.srv = httptest.NewServer(mux)
	t.Cleanup(st.srv.Close)
	return st
}

// lastRangeQuery returns the most recent scoped range-query string received.
func (st *promStub) lastRangeQuery() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.lastQ
}

// modelSeries builds a single-sample instant vector entry with the given
// model-identity label value.
func modelSeries(modelLabel, modelVal string) Series {
	m := map[string]string{modelLabel: modelVal}
	if modelLabel == "model_name" {
		m["engine"] = "0" // real vLLM V1 carries the engine index under data parallelism
	}
	return Series{Metric: m, Values: [][2]interface{}{sample(100, 1)}}
}

// ---------------------------------------------------------------------
// Case 1: a deployment serving exactly one model.
//
// Discovery must return exactly one model; and when a matching selector is
// set, the range query is scoped with the backend's actual label.
// ---------------------------------------------------------------------

// TestModelLabelSingleModelSimulator: the simulator exposes `model`. One
// series; no selector set, so discovery + range run unscoped and the legacy
// `model` path stays operational (this is the path test_engine_histogram.py
// depends on).
func TestModelLabelSingleModelSimulator(t *testing.T) {
	st := newPromStub(t,
		[]Series{modelSeries("model", "llama-3-70b")},
		func(_ string) []Series {
			return []Series{
				{Metric: map[string]string{"model": "llama-3-70b"}, Values: [][2]interface{}{
					sample(100, 3), sample(105, 5),
				}},
			}
		})

	c := NewPromClient(st.srv.URL)
	models, err := c.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(models) != 1 || models[0] != "llama-3-70b" {
		t.Fatalf("expected single model [llama-3-70b], got %v", models)
	}

	// No selector configured: range query must be emitted unscoped.
	out, err := c.QueryRange(context.Background(), `vllm:num_requests_waiting`,
		time.Unix(100, 0), time.Unix(105, 0), 5*time.Second)
	if err != nil {
		t.Fatalf("QueryRange: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 range series, got %d", len(out))
	}
	if q := st.lastRangeQuery(); q != `vllm:num_requests_waiting` {
		t.Errorf("expected unscoped range query, got %q", q)
	}
}

// TestModelLabelSingleModelSelectorSimulator: a single-model simulator with a
// matching selector must scope the range query with the simulator's `model`
// label (legacy behaviour preserved).
func TestModelLabelSingleModelSelectorSimulator(t *testing.T) {
	st := newPromStub(t,
		[]Series{modelSeries("model", "llama-3-70b")},
		func(q string) []Series {
			if !strings.Contains(q, `model="llama-3-70b"`) {
				return []Series{}
			}
			return []Series{
				{Metric: map[string]string{"model": "llama-3-70b"}, Values: [][2]interface{}{
					sample(100, 3), sample(105, 5),
				}},
			}
		})

	c := NewPromClient(st.srv.URL)
	c.SetModelSelector("llama-3-70b")
	if _, err := c.QueryRange(context.Background(), `vllm:num_requests_waiting`,
		time.Unix(100, 0), time.Unix(105, 0), 5*time.Second); err != nil {
		t.Fatalf("QueryRange: %v", err)
	}
	if q := st.lastRangeQuery(); q != `vllm:num_requests_waiting{model="llama-3-70b"}` {
		t.Errorf("expected range query scoped with model label, got %q", q)
	}
}

// ---------------------------------------------------------------------
// Case 2: a deployment serving multiple models (real vLLM, `model_name`).
//
// Discovery must surface every distinct model so the engine's ambiguity guard
// can refuse to average them.
// ---------------------------------------------------------------------

// TestModelLabelMultipleModelsDiscovery: two models under `model_name` must
// both be discovered.
func TestModelLabelMultipleModelsDiscovery(t *testing.T) {
	st := newPromStub(t,
		[]Series{
			modelSeries("model_name", "llama-3-70b"),
			modelSeries("model_name", "mistral-8x7b"),
		},
		nil)

	c := NewPromClient(st.srv.URL)
	models, err := c.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(models) != 2 || models[0] != "llama-3-70b" || models[1] != "mistral-8x7b" {
		t.Fatalf("expected two models [llama-3-70b mistral-8x7b], got %v", models)
	}
}

// ---------------------------------------------------------------------
// Case 3: multiple replicas serving ONE model (real vLLM, `model_name` +
// distinct `engine` index).
//
// Discovery must collapse to a single model (dedup across replicas); a
// scoped range query must target the model and aggregate all replicas.
// ---------------------------------------------------------------------

// TestModelLabelMultipleReplicasOneModel: two replicas of the same model are
// deduplicated to one discovered model.
func TestModelLabelMultipleReplicasOneModel(t *testing.T) {
	st := newPromStub(t,
		[]Series{
			{Metric: map[string]string{"model_name": "llama-3-70b", "engine": "0"}, Values: [][2]interface{}{sample(100, 1)}},
			{Metric: map[string]string{"model_name": "llama-3-70b", "engine": "1"}, Values: [][2]interface{}{sample(100, 1)}},
		},
		nil)

	c := NewPromClient(st.srv.URL)
	models, err := c.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(models) != 1 || models[0] != "llama-3-70b" {
		t.Fatalf("expected replicas to dedupe to one model, got %v", models)
	}
}

// TestModelLabelMultipleReplicasScopedQuery: with a selector set, the range
// query must be scoped with `model_name` (auto-detected) and both replicas
// must come back so the collector can aggregate them.
func TestModelLabelMultipleReplicasScopedQuery(t *testing.T) {
	st := newPromStub(t,
		[]Series{
			modelSeries("model_name", "llama-3-70b"),
		},
		func(q string) []Series {
			if !strings.Contains(q, `model_name="llama-3-70b"`) {
				t.Errorf("range query not scoped to model_name; got %q", q)
				return []Series{}
			}
			// Two replicas of the selected model.
			return []Series{
				{Metric: map[string]string{"model_name": "llama-3-70b", "engine": "0"}, Values: [][2]interface{}{
					sample(100, 10), sample(105, 20),
				}},
				{Metric: map[string]string{"model_name": "llama-3-70b", "engine": "1"}, Values: [][2]interface{}{
					sample(100, 30), sample(105, 40),
				}},
			}
		})

	c := NewPromClient(st.srv.URL)
	c.SetModelSelector("llama-3-70b")
	out, err := c.QueryRange(context.Background(), `vllm:num_requests_running`,
		time.Unix(100, 0), time.Unix(105, 0), 5*time.Second)
	if err != nil {
		t.Fatalf("QueryRange: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected both replicas returned for the selected model, got %d", len(out))
	}
	if q := st.lastRangeQuery(); q != `vllm:num_requests_running{model_name="llama-3-70b"}` {
		t.Errorf("expected range query scoped with model_name, got %q", q)
	}
}

// ---------------------------------------------------------------------
// Case 4: selected-model filtering on a multi-model backend (real vLLM,
// `model_name`).
//
// A configured selector must restrict the range query to that model only,
// and the emitted PromQL must carry a `model_name` matcher — proving the
// auto-detection routed the selector to the real-vLLM label, not the
// simulator's.
// ---------------------------------------------------------------------

// TestModelLabelSelectedModelFiltering: on a two-model backend, selecting one
// model scopes the range query to it (via model_name) and filters the result.
func TestModelLabelSelectedModelFiltering(t *testing.T) {
	st := newPromStub(t,
		[]Series{
			modelSeries("model_name", "llama-3-70b"),
			modelSeries("model_name", "mistral-8x7b"),
		},
		func(q string) []Series {
			// Return only the selected model's series, mimicking Prometheus.
			if strings.Contains(q, `model_name="llama-3-70b"`) {
				return []Series{{Metric: map[string]string{"model_name": "llama-3-70b", "engine": "0"},
					Values: [][2]interface{}{sample(100, 3), sample(105, 5)}}}
			}
			return []Series{}
		})

	c := NewPromClient(st.srv.URL)
	c.SetModelSelector("llama-3-70b")
	out, err := c.QueryRange(context.Background(), `vllm:num_requests_running`,
		time.Unix(100, 0), time.Unix(105, 0), 5*time.Second)
	if err != nil {
		t.Fatalf("QueryRange: %v", err)
	}
	if len(out) != 1 || out[0].Metric["model_name"] != "llama-3-70b" {
		t.Fatalf("expected only the selected model's series, got %+v", out)
	}
	q := st.lastRangeQuery()
	if q != `vllm:num_requests_running{model_name="llama-3-70b"}` {
		t.Errorf("expected range query scoped with model_name, got %q", q)
	}
}
