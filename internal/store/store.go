// Package store provides PostgreSQL persistence for incidents,
// investigations, evidence, and recommendations using pgx.
package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/grafene/fathom/internal/engine"
)

// Store wraps a pgx connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects and returns a Store.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the connection pool.
func (s *Store) Close() {
	s.pool.Close()
}

// ---------------------------------------------------------------------
// Incidents
// ---------------------------------------------------------------------

// Incident is a recorded service incident.
type Incident struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	Severity    string     `json:"severity"`
	ServiceName string     `json:"service_name"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// CreateIncident inserts a new incident record.
func (s *Store) CreateIncident(ctx context.Context, inc Incident) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO incidents (id, title, status, severity, service_name, started_at, ended_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		inc.ID, inc.Title, inc.Status, inc.Severity, inc.ServiceName, inc.StartedAt, inc.EndedAt,
	)
	return err
}

// GetIncident fetches one incident by ID.
func (s *Store) GetIncident(ctx context.Context, id string) (*Incident, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, title, status, severity, service_name, started_at, ended_at, created_at
		FROM incidents WHERE id = $1`, id)

	var inc Incident
	err := row.Scan(&inc.ID, &inc.Title, &inc.Status, &inc.Severity, &inc.ServiceName, &inc.StartedAt, &inc.EndedAt, &inc.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &inc, nil
}

// ListIncidents returns incidents newest-first.
func (s *Store) ListIncidents(ctx context.Context, limit int) ([]Incident, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, status, severity, service_name, started_at, ended_at, created_at
		FROM incidents ORDER BY started_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	incidents := []Incident{}
	for rows.Next() {
		var inc Incident
		if err := rows.Scan(&inc.ID, &inc.Title, &inc.Status, &inc.Severity, &inc.ServiceName, &inc.StartedAt, &inc.EndedAt, &inc.CreatedAt); err != nil {
			return nil, err
		}
		incidents = append(incidents, inc)
	}
	return incidents, rows.Err()
}

// ---------------------------------------------------------------------
// Investigations + evidence + recommendations (single transaction)
// ---------------------------------------------------------------------

// InvestigationRecord pairs the stored investigation with its ID.
type InvestigationRecord struct {
	ID       string            `json:"id"`
	Incident string            `json:"incident_id"`
	Result   *engine.Result    `json:"result"`
}

// SaveInvestigation persists an investigation result atomically:
// investigation row, all evidence items, and all recommendations.
func (s *Store) SaveInvestigation(ctx context.Context, invID string, result *engine.Result) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO investigations (id, incident_id, likely_cause, confidence, summary, executed_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		invID, result.Request.ServiceName+"-"+result.Request.StartTime.Format("20060102150405"),
		result.Diagnosis.LikelyCause, result.Diagnosis.Confidence, result.Diagnosis.Summary, result.ExecutedAt,
	)
	if err != nil {
		return fmt.Errorf("insert investigation: %w", err)
	}

	for _, f := range result.Diagnosis.Findings {
		_, err = tx.Exec(ctx, `
			INSERT INTO evidence_items (id, investigation_id, metric_name, observation, baseline_value, incident_value, unit, relevance_type)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			invID+"-ev-"+f.MetricName, invID, f.MetricName, f.Observation, f.Baseline, f.Incident, f.Unit, string(f.Relevance),
		)
		if err != nil {
			return fmt.Errorf("insert evidence: %w", err)
		}
	}

	for i, rec := range result.Diagnosis.Recommendations {
		_, err = tx.Exec(ctx, `
			INSERT INTO recommendations (id, investigation_id, step_order, action_text)
			VALUES ($1, $2, $3, $4)`,
			fmt.Sprintf("%s-rec-%d", invID, i), invID, i+1, rec,
		)
		if err != nil {
			return fmt.Errorf("insert recommendation: %w", err)
		}
	}

	return tx.Commit(ctx)
}

// GetInvestigation fetches a stored investigation with evidence and recommendations.
func (s *Store) GetInvestigation(ctx context.Context, id string) (*InvestigationRecord, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, incident_id, likely_cause, confidence, summary, executed_at
		FROM investigations WHERE id = $1`, id)

	var rec InvestigationRecord
	var cause, conf, summary string
	var executed time.Time
	if err := row.Scan(&rec.ID, &rec.Incident, &cause, &conf, &summary, &executed); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	rec.Result = &engine.Result{
		Diagnosis: engine.Diagnosis{
			LikelyCause: cause,
			Confidence:  conf,
			Summary:     summary,
		},
		ExecutedAt: executed,
	}

	// Evidence items
	rows, err := s.pool.Query(ctx, `
		SELECT metric_name, observation, baseline_value, incident_value, unit, relevance_type
		FROM evidence_items WHERE investigation_id = $1 ORDER BY created_at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f engine.Finding
		var rel string
		if err := rows.Scan(&f.MetricName, &f.Observation, &f.Baseline, &f.Incident, &f.Unit, &rel); err != nil {
			return nil, err
		}
		f.Relevance = engine.Relevance(rel)
		rec.Result.Diagnosis.Findings = append(rec.Result.Diagnosis.Findings, f)
	}

	// Recommendations
	recRows, err := s.pool.Query(ctx, `
		SELECT action_text FROM recommendations WHERE investigation_id = $1 ORDER BY step_order`, id)
	if err != nil {
		return nil, err
	}
	defer recRows.Close()
	for recRows.Next() {
		var action string
		if err := recRows.Scan(&action); err != nil {
			return nil, err
		}
		rec.Result.Diagnosis.Recommendations = append(rec.Result.Diagnosis.Recommendations, action)
	}

	return &rec, nil
}
