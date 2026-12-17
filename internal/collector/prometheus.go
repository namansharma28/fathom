// Package collector queries Prometheus for inference telemetry time-series.
//
// Fathom issues read-only PromQL range queries against an external
// Prometheus server. No metric data is stored long-term here; only
// investigation windows are fetched on demand.
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// PromClient queries a Prometheus HTTP API v1 endpoint.
type PromClient struct {
	baseURL string
	http    *http.Client
	// model, when non-empty, scopes every query to one vLLM served model via
	// the deployment's model-identity label (set from VLLM_MODEL /
	// ModelSelector). Real vLLM V1 servers label telemetry with
	// `model_name` (plus an `engine` index under data parallelism); Fathom's
	// simulator uses `model`. The label in use is auto-detected per query
	// probe, so the same configuration works against either.
	model string
	// modelLabel is the model-identity label the backend actually uses
	// ("model_name" on a real vLLM server, "model" on Fathom's simulator).
	// Empty until detected; see detectModelLabel.
	modelLabel string
	// modelLabelProbeAt records when detection last ran; an inconclusive
	// result (no vLLM telemetry yet) is re-probed at most once per probeTTL
	// to avoid hammering a telemetry-free backend with instant queries.
	modelLabelProbeAt time.Time
	// mu guards lazy detection of modelLabel under concurrent queries.
	mu sync.Mutex
}

// NewPromClient creates a client for the given Prometheus base URL.
func NewPromClient(baseURL string) *PromClient {
	return &PromClient{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

// SetModelSelector scopes subsequent queries to a single served-model value.
// The backend's model-identity label (real vLLM: `model_name`, simulator:
// `model`) is auto-detected; see scopeQuery.
func (c *PromClient) SetModelSelector(model string) { c.model = model }

// ModelSelector returns the currently configured model scope ("" = unscoped).
func (c *PromClient) ModelSelector() string { return c.model }

// probeTTL is how long an inconclusive model-label probe (no vLLM telemetry
// visible yet) is considered fresh before the next scoped query retries it.
const probeTTL = 30 * time.Second

// modelLabelCandidates are the labels that identify the served model on
// vLLM telemetry, in detection priority:
//   - "model_name": real vLLM V1 servers (labelnames = ["model_name", "engine"])
//   - "model": Fathom's simulator exposition
//
// A series carrying both labels keeps the real-vLLM `model_name` value.
var modelLabelCandidates = []string{"model_name", "model"}

// modelLabelFor returns which of the two label candidates a series actually
// carries ("" when the series is unlabelled, e.g. a manual Prometheus
// override without any model identity).
func modelLabelFor(metric map[string]string) string {
	for _, l := range modelLabelCandidates {
		if metric[l] != "" {
			return l
		}
	}
	return ""
}

// detectModelLabel probes the backend with one unscoped instant query and
// records which model-identity label its vLLM series actually carry, so all
// later scoped queries target the right one. Without detection, a scoped
// query against a label the backend doesn't use returns empty results
// silently. Returned values:
//   - "model_name" or "model" — observed on the backend; cached for the
//     client's lifetime;
//   - "-" — the probe succeeded but no series carried a model-identity
//     label, so there is nothing to scope by;
//   - "" — probe inconclusive (error or no vLLM telemetry yet); not cached,
//     the next call retries.
func (c *PromClient) detectModelLabel(ctx context.Context) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.modelLabel != "" {
		return c.modelLabel
	}
	// Inconclusive probes are throttled: re-probe at most once per probeTTL.
	if time.Since(c.modelLabelProbeAt) < probeTTL {
		return ""
	}
	c.modelLabelProbeAt = time.Now()

	series, err := c.queryUnscoped(ctx, `vllm:num_requests_running`, time.Now())
	if err != nil || len(series) == 0 {
		// Transient error or no vLLM telemetry yet: not cached; retry on the
		// next scoped query after probeTTL.
		return ""
	}
	c.modelLabel = "-"
	for _, s := range series {
		if l := modelLabelFor(s.Metric); l != "" {
			c.modelLabel = l
			break
		}
	}
	return c.modelLabel
}

// scopeQuery appends a model-identity matcher to a PromQL expression so every
// series is restricted to the configured vLLM model, using the label the
// backend actually uses (`model_name` on real vLLM, `model` on the
// simulator). The matcher is appended to the bare metric name, which is valid
// for histogram component queries too (e.g.
// `vllm:time_to_first_token_seconds_bucket{model="m"}` for `_bucket`/`_sum`/
// `_count` suffixes).
//
// When no detection has been cached yet the legacy simulator label `model`
// is used, matching Fathom's historical behaviour; a scoped query on a
// label the backend lacks returns empty results loudly rather than silently
// combining models, and the caller's ambiguity guard still applies.
func (c *PromClient) scopeQuery(ctx context.Context, query string) string {
	if c.model == "" {
		return query
	}
	label := c.detectModelLabel(ctx)
	if label == "-" {
		// Backend series carry no model-identity label: nothing to scope by.
		return query
	}
	if label == "" {
		label = "model"
	}
	if strings.Contains(query, "{") {
		// Already has a selector (e.g. from a manual override): merge.
		return strings.Replace(query, "{", fmt.Sprintf("{%s=%q,", label, c.model), 1)
	}
	return fmt.Sprintf("%s{%s=%q}", query, label, c.model)
}

// DiscoverModels lists distinct served-model values currently present on
// vLLM telemetry (reading whichever of `model_name`/`model` the series
// carry). Used to detect multi-model deployments: when several models are
// served and none is configured, investigations must fail with an actionable
// error instead of silently averaging unrelated models together.
func (c *PromClient) DiscoverModels(ctx context.Context) ([]string, error) {
	series, err := c.Query(ctx, `vllm:num_requests_running`, time.Now())
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var models []string
	for _, s := range series {
		for _, l := range modelLabelCandidates {
			if m := s.Metric[l]; m != "" && !seen[m] {
				seen[m] = true
				models = append(models, m)
				break
			}
		}
	}
	sort.Strings(models)
	return models, nil
}

// doGet executes an authenticated-free GET against a fully-built Prometheus
// API URL and returns the response (caller must Close the body).
func (c *PromClient) doGet(ctx context.Context, u *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus query failed: %w", err)
	}
	return resp, nil
}

// queryUnscoped runs an instant query without model scoping. Used by
// DetectModelLabel probes and by Ping; the public Query always scopes.
func (c *PromClient) queryUnscoped(ctx context.Context, query string, at time.Time) ([]Series, error) {
	u, err := url.Parse(c.baseURL + "/api/v1/query")
	if err != nil {
		return nil, fmt.Errorf("invalid prometheus URL: %w", err)
	}
	params := u.Query()
	params.Set("query", query)
	params.Set("time", fmt.Sprintf("%.0f", float64(at.Unix())))
	u.RawQuery = params.Encode()

	resp, err := c.doGet(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}

	// Instant queries return a polymorphic result (vector/scalar/string),
	// so decode the envelope first and the result payload conditionally.
	var parsed struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string          `json:"resultType"`
			Result     json.RawMessage `json:"result"`
		} `json:"data"`
		ErrorType string `json:"errorType,omitempty"`
		Error     string `json:"error,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode prometheus response: %w", err)
	}
	if parsed.Status != "success" {
		return nil, fmt.Errorf("prometheus query error: %s (%s)", parsed.Error, parsed.ErrorType)
	}
	if parsed.Data.ResultType != "vector" {
		return nil, nil // scalar/string results carry no per-series samples
	}
	var series []Series
	if err := json.Unmarshal(parsed.Data.Result, &series); err != nil {
		return nil, fmt.Errorf("decode prometheus vector result: %w", err)
	}
	return series, nil
}

// rangeUnscoped runs a range query without model scoping.
func (c *PromClient) rangeUnscoped(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Series, error) {
	u, err := url.Parse(c.baseURL + "/api/v1/query_range")
	if err != nil {
		return nil, fmt.Errorf("invalid prometheus URL: %w", err)
	}
	params := u.Query()
	params.Set("query", query)
	params.Set("start", fmt.Sprintf("%.0f", float64(start.Unix())))
	params.Set("end", fmt.Sprintf("%.0f", float64(end.Unix())))
	params.Set("step", fmt.Sprintf("%ds", int(step.Seconds())))
	u.RawQuery = params.Encode()

	resp, err := c.doGet(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}

	var parsed queryRangeResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode prometheus response: %w", err)
	}
	if parsed.Status != "success" {
		return nil, fmt.Errorf("prometheus query error: %s (%s)", parsed.Error, parsed.ErrorType)
	}
	return parsed.Data.Result, nil
}

// Series is a single labelled time-series: labels + (timestamp, value) pairs.
type Series struct {
	Metric map[string]string `json:"metric"`
	Values [][2]interface{}  `json:"values"` // [unix_ts, "value_string"]
}

type queryRangeResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string   `json:"resultType"`
		Result     []Series `json:"result"`
	} `json:"data"`
	ErrorType string `json:"errorType,omitempty"`
	Error     string `json:"error,omitempty"`
}

// QueryRange executes a PromQL range query, scoped to the configured model
// when a selector is set. Example: `avg_over_time(vllm:num_requests_waiting[5m])`.
func (c *PromClient) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Series, error) {
	return c.rangeUnscoped(ctx, c.scopeQuery(ctx, query), start, end, step)
}

// Query executes an instant PromQL query, scoped to the configured model when
// a selector is set. Prometheus returns vectors, scalars, or strings depending
// on the expression; only vector results are converted to Series, other result
// types yield no samples.
func (c *PromClient) Query(ctx context.Context, query string, at time.Time) ([]Series, error) {
	return c.queryUnscoped(ctx, c.scopeQuery(ctx, query), at)
}

// Ping verifies that Prometheus is reachable (unscoped probe).
func (c *PromClient) Ping(ctx context.Context) error {
	_, err := c.queryUnscoped(ctx, "1", time.Now())
	return err
}
