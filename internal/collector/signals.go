// Signal definitions for the inference diagnosis domain.
//
// Each signal maps to a PromQL query against simulated or real
// vLLM / DCGM telemetry. Values are aggregated per investigation window.
package collector

import "time"

// SignalKey identifies a telemetry signal used by the diagnosis engine.
type SignalKey string

const (
	SignalTTFTP95       SignalKey = "ttft_p95_seconds"
	SignalTPOTP95       SignalKey = "tpot_p95_seconds"
	SignalQueueDepth    SignalKey = "num_requests_waiting"
	SignalRunningReqs   SignalKey = "num_requests_running"
	SignalCompletedReqs SignalKey = "request_success_total"
	SignalPreemptions   SignalKey = "num_preemptions_total"
	SignalKVCacheUsage  SignalKey = "kv_cache_usage_perc"
	SignalGPUUtil       SignalKey = "gpu_util_percent"
	SignalGPUMemUsed    SignalKey = "gpu_mem_used_mb"
	SignalGPUTemp       SignalKey = "gpu_temp_celsius"
	SignalAvgPrompt     SignalKey = "avg_prompt_tokens"
	SignalArrivalRate   SignalKey = "request_arrival_rate_rps"
)

// Signal describes a single telemetry signal: its PromQL query and units.
type Signal struct {
	Key      SignalKey
	PromQL   string
	Unit     string
	Friendly string // human-readable name for evidence reports
	Counter  bool   // true if the metric is a monotonic counter (use rate/increase)

	// PreAggregated marks signals whose underlying metric is already a
	// summary statistic (e.g. a per-scrape P95 gauge) rather than raw
	// observations. Window statistics over such series are approximations
	// (a quantile of quantiles); when HistogramBase is available the engine
	// prefers histogram-derived statistics instead.
	PreAggregated bool `json:"pre_aggregated,omitempty"`

	// HistogramBase, when set, names the base metric of a Prometheus native
	// histogram (<base>_bucket/_sum/_count counters). Whole-window quantiles
	// and the mean are then computed from the buckets — true
	// observation-level statistics — instead of from the step series above.
	HistogramBase string `json:"histogram_base,omitempty"`
}

// signals defines the full catalogue of queried telemetry signals.
// These PromQL queries match the simulator's exposition format. TTFT and
// TPOT additionally declare HistogramBase entries following real vLLM
// conventions (vllm:time_to_first_token_seconds_bucket{le=...} etc.); when
// those histograms exist in Prometheus, whole-window quantiles are computed
// from buckets instead of averaging the per-step P95 gauges.
var signals = map[SignalKey]Signal{
	SignalTTFTP95: {
		Key:           SignalTTFTP95,
		PromQL:        `vllm:time_to_first_token_seconds_p95`,
		Unit:          "seconds",
		Friendly:      "Time to First Token (P95)",
		PreAggregated: true,
		HistogramBase: `vllm:time_to_first_token_seconds`,
	},
	SignalTPOTP95: {
		Key:           SignalTPOTP95,
		PromQL:        `vllm:request_time_per_output_token_seconds_p95`,
		Unit:          "seconds",
		Friendly:      "Time per Output Token (P95)",
		PreAggregated: true,
		HistogramBase: `vllm:request_time_per_output_token_seconds`,
	},
	SignalQueueDepth: {
		Key:      SignalQueueDepth,
		PromQL:   `vllm:num_requests_waiting`,
		Unit:     "requests",
		Friendly: "Waiting Requests (Queue Depth)",
	},
	SignalRunningReqs: {
		Key:      SignalRunningReqs,
		PromQL:   `vllm:num_requests_running`,
		Unit:     "requests",
		Friendly: "Running Requests",
	},
	SignalCompletedReqs: {
		Key:      SignalCompletedReqs,
		PromQL:   `vllm:request_success_total`,
		Unit:     "count",
		Friendly: "Completed Requests",
		Counter:  true,
	},
	SignalKVCacheUsage: {
		Key:      SignalKVCacheUsage,
		PromQL:   `vllm:kv_cache_usage_perc`,
		Unit:     "ratio",
		Friendly: "KV Cache Usage",
	},
	SignalPreemptions: {
		// vLLM V1 exposes vllm:num_preemptions_total as a monotonic counter
		// (name derived from vLLM V1 metric declarations; the _total suffix
		// follows the Prometheus exposition convention for counters; not
		// yet verified against a live vLLM endpoint). The scheduler
		// increments it on every preemption/recompute. Window statistics
		// use per-step counter deltas, so the value is preemptions
		// observed per step.
		Key:      SignalPreemptions,
		PromQL:   `vllm:num_preemptions_total`,
		Unit:     "preemptions/step",
		Friendly: "Request Preemptions",
		Counter:  true,
	},
	SignalGPUUtil: {
		Key:      SignalGPUUtil,
		PromQL:   `simulated:gpu_utilization_percent`,
		Unit:     "percent",
		Friendly: "GPU Utilization (simulated)",
	},
	SignalGPUMemUsed: {
		Key:      SignalGPUMemUsed,
		PromQL:   `simulated:gpu_memory_used_mb`,
		Unit:     "MB",
		Friendly: "GPU Memory Used (simulated)",
	},
	SignalGPUTemp: {
		Key:      SignalGPUTemp,
		PromQL:   `simulated:gpu_temperature_celsius`,
		Unit:     "°C",
		Friendly: "GPU Temperature (simulated)",
	},
	// SignalAvgPrompt: simulator-specific metric (simulated: prefix; the
	// simulator HELP text itself marks it "no vLLM V1 equivalent"). Real
	// vLLM deployments can source an equivalent from the
	// vllm:request_prompt_tokens histogram (mean via sum/count), but no
	// such integration exists yet — treat as unavailable outside the
	// simulator.
	SignalAvgPrompt: {
		Key:      SignalAvgPrompt,
		PromQL:   `simulated:avg_prompt_tokens`,
		Unit:     "tokens",
		Friendly: "Average Prompt Tokens (simulated)",
	},
	// SignalArrivalRate: simulator-specific metric (simulated: prefix; the
	// simulator HELP text itself notes "vLLM does not expose arrival
	// telemetry"). A real vLLM deployment has no native equivalent; a
	// gateway/load-balancer integration would be required — treat as
	// unavailable outside the simulator.
	SignalArrivalRate: {
		Key:      SignalArrivalRate,
		PromQL:   `simulated:request_arrival_rate_rps`,
		Unit:     "requests/second",
		Friendly: "Request Arrival Rate (simulated)",
	},
}

// GetSignal returns the signal definition for a key.
func GetSignal(key SignalKey) (Signal, bool) {
	s, ok := signals[key]
	return s, ok
}

// AllSignals returns every registered signal definition.
func AllSignals() []Signal {
	out := make([]Signal, 0, len(signals))
	for _, s := range signals {
		out = append(out, s)
	}
	return out
}

// Observation is a single timestamped value for a signal.
type Observation struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// SignalSeries is the collected time-series for one signal over a window.
type SignalSeries struct {
	Key          SignalKey     `json:"key"`
	FriendlyName string        `json:"friendly_name"`
	Unit         string        `json:"unit"`
	Observations []Observation `json:"observations"`
}
