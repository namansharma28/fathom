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

	inv := engine.NewInvestigator(prom, engine.GateConfig{
		AnomalyThreshold: cfg.AnomalyThreshold,
		ZScoreThreshold:  cfg.ZScoreThreshold,
		AbstentionMargin: cfg.AbstentionMargin,
	})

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
