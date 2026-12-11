-- Fathom PostgreSQL Database Initialization Schema

CREATE TABLE IF NOT EXISTS incidents (
    id VARCHAR(64) PRIMARY KEY,
    title VARCHAR(255) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'open', -- 'open', 'investigating', 'resolved'
    severity VARCHAR(32) NOT NULL DEFAULT 'medium', -- 'critical', 'high', 'medium', 'low'
    service_name VARCHAR(128) NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS investigations (
    id VARCHAR(64) PRIMARY KEY,
    incident_id VARCHAR(64) NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    likely_cause VARCHAR(255) NOT NULL,
    confidence VARCHAR(32) NOT NULL, -- 'HIGH', 'MEDIUM', 'LOW'
    summary TEXT NOT NULL,
    executed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS evidence_items (
    id VARCHAR(64) PRIMARY KEY,
    investigation_id VARCHAR(64) NOT NULL REFERENCES investigations(id) ON DELETE CASCADE,
    metric_name VARCHAR(128) NOT NULL,
    observation TEXT NOT NULL,
    baseline_value DOUBLE PRECISION NOT NULL,
    incident_value DOUBLE PRECISION NOT NULL,
    unit VARCHAR(32) NOT NULL,
    relevance_type VARCHAR(32) NOT NULL, -- 'SUPPORTS', 'REFUTES', 'NEUTRAL'
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS recommendations (
    id VARCHAR(64) PRIMARY KEY,
    investigation_id VARCHAR(64) NOT NULL REFERENCES investigations(id) ON DELETE CASCADE,
    step_order INT NOT NULL,
    action_text TEXT NOT NULL,
    verification_query TEXT
);

CREATE INDEX IF NOT EXISTS idx_incidents_started ON incidents(started_at DESC);
CREATE INDEX IF NOT EXISTS idx_investigations_incident ON investigations(incident_id);
CREATE INDEX IF NOT EXISTS idx_evidence_investigation ON evidence_items(investigation_id);
