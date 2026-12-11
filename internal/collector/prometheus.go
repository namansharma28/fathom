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
	"time"
)

// PromClient queries a Prometheus HTTP API v1 endpoint.
type PromClient struct {
	baseURL string
	http    *http.Client
}

// NewPromClient creates a client for the given Prometheus base URL.
func NewPromClient(baseURL string) *PromClient {
	return &PromClient{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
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

// QueryRange executes a PromQL range query.
// query example: `avg_over_time(vllm:num_requests_waiting[5m])`
func (c *PromClient) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Series, error) {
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

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus query failed: %w", err)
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

// Query executes an instant PromQL query (e.g. to check liveness or current value).
// Prometheus returns vectors, scalars, or strings depending on the expression;
// only vector results are converted to Series, other result types yield no samples.
func (c *PromClient) Query(ctx context.Context, query string, at time.Time) ([]Series, error) {
	u, err := url.Parse(c.baseURL + "/api/v1/query")
	if err != nil {
		return nil, fmt.Errorf("invalid prometheus URL: %w", err)
	}

	params := u.Query()
	params.Set("query", query)
	params.Set("time", fmt.Sprintf("%.0f", float64(at.Unix())))
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus query failed: %w", err)
	}
	defer resp.Body.Close()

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

// Ping verifies that Prometheus is reachable.
func (c *PromClient) Ping(ctx context.Context) error {
	_, err := c.Query(ctx, "1", time.Now())
	return err
}
