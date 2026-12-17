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
