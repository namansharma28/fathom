// Fathom control plane entrypoint.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/grafene/fathom/internal/api"
	"github.com/grafene/fathom/internal/collector"
	"github.com/grafene/fathom/internal/config"
	"github.com/grafene/fathom/internal/engine"
	"github.com/grafene/fathom/internal/store"
)

func main() {
	cfg := config.Load()

	prom := collector.NewPromClient(cfg.PrometheusURL)
	// Optional model scoping: when VLLM_MODEL is set, all Prometheus queries
	// are restricted to that model's series. The collector auto-detects the
	// model-identity label the backend actually uses (`model_name` on real
	// vLLM, `model` on the simulator) and applies the matcher to it.
	if cfg.ModelSelector != "" {
		prom.SetModelSelector(cfg.ModelSelector)
		log.Printf("model selector configured: %s", cfg.ModelSelector)
	}

	// Phase 4D.2.4.3: wire the telemetry tuning knobs (investigation/baseline
	// durations, scrape interval, and the mandatory/optional key split) through
	// to the engine so the K=2 freshness barrier and frozen-window collection
	// use the configured values.
	//
	// Phase 4D.2.4.3.2: DefaultTelemetryOptions validates the key sets and
	// durations up front; a misconfiguration (e.g. negative duration from an
	// env var) is a fatal boot error, not a silent fallback.
	telemetryOpts, err := collector.DefaultTelemetryOptions(
		cfg.InvestigationDuration,
		cfg.BaselineDuration,
		cfg.ScrapeInterval,
	)
	if err != nil {
		log.Fatalf("invalid telemetry configuration: %v", err)
	}
	inv, err := engine.NewInvestigator(prom, engine.GateConfig{
		AnomalyThreshold: cfg.AnomalyThreshold,
		ZScoreThreshold:  cfg.ZScoreThreshold,
		AbstentionMargin: cfg.AbstentionMargin,
	}, telemetryOpts)
	if err != nil {
		log.Fatalf("invalid telemetry options: %v", err)
	}

	// PostgreSQL is optional at boot: the API still serves investigations
	// without persistence when the database is unreachable.
	var st *store.Store
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if dbURL := os.Getenv("DATABASE_URL"); dbURL != "" || cfg.DatabaseURL != "" {
		s, err := store.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Printf("WARN: postgres unavailable, running without persistence: %v", err)
		} else {
			st = s
			log.Printf("connected to postgres")
		}
	}
	if st != nil {
		defer st.Close()
	}

	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	srv := api.NewServer(cfg, prom, inv, st)
	router := srv.Router()

	addr := ":" + cfg.Port
	log.Printf("Fathom control plane listening on %s (prometheus=%s)", addr, cfg.PrometheusURL)

	go func() {
		if err := router.Run(addr); err != nil {
			log.Fatalf("http server failed: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("shutting down")
}
