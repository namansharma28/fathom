// Package config loads Fathom configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds all runtime configuration for the Fathom control plane.
type Config struct {
	Port          string
	PrometheusURL string
	DatabaseURL   string

	// ModelSelector optionally restricts all telemetry queries to one vLLM
	// served model. Real vLLM V1 servers label telemetry `model_name`
	// (plus `engine`); Fathom's simulator uses `model`. The collector
	// auto-detects which label the backend uses, so one configuration value
	// works against either. When empty and a deployment serves multiple
	// models, investigations fail with an actionable ambiguity error instead
	// of silently averaging unrelated models together.
	ModelSelector string

	// Baseline & investigation tuning
	BaselineWindow    time.Duration // how far back the baseline window extends
	AnomalyThreshold  float64       // % deviation vs baseline considered anomalous
	ScrapeStepSeconds int           // Prometheus query step size in seconds

	// Phase 4C.2 detection gate + abstention:
	//  - ZScoreThreshold: absolute Z-score above which a signal is clear
	//    incident evidence. A signal's Z-score is |incidentMean-baselineMean|
	//    / baselineStdDev; it is nil for pre-aggregated/histogram-sourced
	//    signals (which have no distributional std-dev), in which case the
	//    gate falls back to AnomalyThreshold on the % deviation.
	//  - AbstentionMargin: minimum gap between the best and second-best
	//    hypothesis confidence below which the engine refuses to name a single
	//    root cause and reports INCIDENT_UNDETERMINED instead.
	//    A nil pointer means "unconfigured" (default 0.10 applies);
	//    a pointer to 0.0 means "explicitly disabled" (margin = 0, always assert).
	ZScoreThreshold  float64
	AbstentionMargin *float64

	// Phase 4D.2.4.3 investigation tuning
	//  - InvestigationDuration: fixed window [t_inject, t_inject+InvestigationDuration]
	//    in which all incident samples are collected and the freshness barrier is monitored.
	InvestigationDuration time.Duration
	//  - BaselineDuration: how far back from t_inject the baseline window extends
	//    ([t_inject - BaselineDuration, t_inject)). Frozen before simulator reset.
	BaselineDuration time.Duration
	//  - ScrapeInterval: configured scrape interval; used as the maximum permitted
	//    gap between consecutive samples in the K=2 freshness barrier (default 2s).
	ScrapeInterval time.Duration
}

// Load reads configuration from the environment, applying sensible defaults.
func Load() *Config {
	return &Config{
		Port:          envOr("PORT", "8080"),
		PrometheusURL: envOr("PROMETHEUS_URL", "http://localhost:9090"),
		DatabaseURL:   envOr("DATABASE_URL", "postgres://fathom:fathom_dev_password@localhost:5432/fathom_db?sslmode=disable"),

		ModelSelector: envOr("VLLM_MODEL", ""),

		BaselineWindow:    durationOr("BASELINE_WINDOW", 10*time.Minute),
		AnomalyThreshold:  floatOr("ANOMALY_THRESHOLD", 50.0),
		ScrapeStepSeconds: intOr("SCRAPE_STEP_SECONDS", 5),

		ZScoreThreshold:  floatOr("Z_SCORE_THRESHOLD", 2.0),
		AbstentionMargin: floatPtrOr("ABSTENTION_MARGIN", 0.10),

		InvestigationDuration: durationOr("INVESTIGATION_DURATION", 10*time.Minute),
		BaselineDuration:      durationOr("BASELINE_DURATION", 10*time.Minute),
		ScrapeInterval:        durationOr("SCRAPE_INTERVAL", 2*time.Second),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func durationOr(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}

func floatOr(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

func intOr(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

func floatPtrOr(key string, fallback float64) *float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return &f
		}
	}
	// Return nil to signal "not explicitly configured" (will use fallback in evaluator).
	// The evaluator distinguishes nil (unconfigured -> default) from *float64==0 (explicitly disabled).
	return nil
}
