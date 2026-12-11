// Package api exposes Fathom's HTTP API (Gin).
//
// Endpoints:
//   GET  /healthz                          – liveness + dependency check
//   POST /api/v1/investigations            – run an investigation over a window
//   GET  /api/v1/investigations            – list stored investigations
//   GET  /api/v1/investigations/:id        – fetch one investigation + evidence
//   POST /api/v1/incidents                 – record an incident
//   GET  /api/v1/incidents                 – list incidents
//   GET  /api/v1/signals                   – catalogue of collected telemetry signals
package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/grafene/fathom/internal/collector"
	"github.com/grafene/fathom/internal/config"
	"github.com/grafene/fathom/internal/engine"
	"github.com/grafene/fathom/internal/store"
)

// Server wires together HTTP handlers and core services.
type Server struct {
	cfg          *config.Config
	prom         *collector.PromClient
	investigator *engine.Investigator
	store        *store.Store
}

// NewServer builds the API server.
func NewServer(cfg *config.Config, prom *collector.PromClient, inv *engine.Investigator, st *store.Store) *Server {
	return &Server{cfg: cfg, prom: prom, investigator: inv, store: st}
}

// Router builds the Gin engine with all routes registered.
func (s *Server) Router() *gin.Engine {
	r := gin.Default()

	r.GET("/healthz", s.handleHealth)

	v1 := r.Group("/api/v1")
	{
		v1.POST("/investigations", s.handleRunInvestigation)
		v1.GET("/investigations", s.handleListInvestigations)
		v1.GET("/investigations/:id", s.handleGetInvestigation)
		v1.POST("/incidents", s.handleCreateIncident)
		v1.GET("/incidents", s.handleListIncidents)
		v1.GET("/signals", s.handleListSignals)
	}

	return r
}

// ---------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------

func (s *Server) handleHealth(c *gin.Context) {
	ctx := c.Request.Context()

	promOK := s.prom.Ping(ctx) == nil
	dbOK := true
	if s.store != nil {
		if _, err := s.store.ListIncidents(ctx, 1); err != nil {
			dbOK = false
		}
	}

	status := http.StatusOK
	if !promOK || !dbOK {
		status = http.StatusServiceUnavailable
	}
	c.JSON(status, gin.H{
		"status":     map[bool]string{true: "ok", false: "degraded"}[promOK && dbOK],
		"prometheus": promOK,
		"postgres":   dbOK,
		"time":       time.Now().UTC(),
	})
}

// runInvestigationRequest is the POST /api/v1/investigations payload.
type runInvestigationRequest struct {
	ServiceName string `json:"service_name" binding:"required"`
	StartTime   string `json:"start_time" binding:"required"` // RFC3339
	EndTime     string `json:"end_time" binding:"required"`   // RFC3339
}

func (s *Server) handleRunInvestigation(c *gin.Context) {
	var req runInvestigationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request: " + err.Error()})
		return
	}

	start, err := time.Parse(time.RFC3339, req.StartTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "start_time must be RFC3339 (e.g. 2026-12-12T01:00:00Z)"})
		return
	}
	end, err := time.Parse(time.RFC3339, req.EndTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "end_time must be RFC3339"})
		return
	}

	result, err := s.investigator.Investigate(c.Request.Context(), engine.Request{
		ServiceName: req.ServiceName,
		StartTime:   start,
		EndTime:     end,
	})
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	// Persist if a store is attached (best-effort; investigation still returned).
	invID := fmt.Sprintf("inv-%d", time.Now().UnixNano())
	if s.store != nil {
		if err := s.store.SaveInvestigation(c.Request.Context(), invID, result); err != nil {
			c.Header("X-Fathom-Persist-Warning", err.Error())
		} else {
			c.Header("X-Fathom-Investigation-Id", invID)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"id":       invID,
		"investigated_at": result.ExecutedAt,
		"window": gin.H{
			"service_name": result.Request.ServiceName,
			"start":        result.Request.StartTime,
			"end":          result.Request.EndTime,
		},
		"diagnosis":     result.Diagnosis,
		"signal_deltas": result.Deltas,
	})
}

func (s *Server) handleListInvestigations(c *gin.Context) {
	// Investigations are stored against incident keys; listing is served
	// from the incidents table for now (result lookup via GET :id).
	incidents, err := s.store.ListIncidents(c.Request.Context(), 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"incidents": incidents})
}

func (s *Server) handleGetInvestigation(c *gin.Context) {
	rec, err := s.store.GetInvestigation(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if rec == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "investigation not found"})
		return
	}
	c.JSON(http.StatusOK, rec)
}

type createIncidentRequest struct {
	Title       string `json:"title" binding:"required"`
	ServiceName string `json:"service_name" binding:"required"`
	Severity    string `json:"severity"`
	StartedAt   string `json:"started_at" binding:"required"`
	EndedAt     string `json:"ended_at"`
}

func (s *Server) handleCreateIncident(c *gin.Context) {
	var req createIncidentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	start, err := time.Parse(time.RFC3339, req.StartedAt)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "started_at must be RFC3339"})
		return
	}

	severity := req.Severity
	if severity == "" {
		severity = "medium"
	}

	inc := store.Incident{
		ID:          fmt.Sprintf("inc-%d", time.Now().UnixNano()),
		Title:       req.Title,
		Status:      "open",
		Severity:    severity,
		ServiceName: req.ServiceName,
		StartedAt:   start,
	}
	if req.EndedAt != "" {
		if end, err := time.Parse(time.RFC3339, req.EndedAt); err == nil {
			inc.EndedAt = &end
			inc.Status = "resolved"
		}
	}

	if err := s.store.CreateIncident(c.Request.Context(), inc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, inc)
}

func (s *Server) handleListIncidents(c *gin.Context) {
	incidents, err := s.store.ListIncidents(c.Request.Context(), 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"incidents": incidents})
}

func (s *Server) handleListSignals(c *gin.Context) {
	signals := collector.AllSignals()
	c.JSON(http.StatusOK, gin.H{
		"count":   len(signals),
		"signals": signals,
		"note":    "GPU metrics are SIMULATED in the local environment. Real deployments map these keys onto vLLM histograms and DCGM exporters.",
	})
}
