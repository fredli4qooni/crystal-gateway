CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY,
    email TEXT UNIQUE NOT NULL,
    full_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('frontliner', 'reviewer', 'admin')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS credit_applications (
    id UUID PRIMARY KEY,
    trace_id TEXT NOT NULL,
    applicant_name_masked TEXT NOT NULL DEFAULT '',
    nik_masked TEXT NOT NULL DEFAULT '',
    account_masked TEXT NOT NULL DEFAULT '',
    features_json JSONB NOT NULL,
    model_version TEXT NOT NULL,
    model_lane TEXT NOT NULL,
    default_probability DOUBLE PRECISION NOT NULL,
    risk_tier TEXT NOT NULL CHECK (risk_tier IN ('APPROVE', 'MANUAL_REVIEW', 'REJECT')),
    approve_threshold DOUBLE PRECISION NOT NULL,
    reject_threshold DOUBLE PRECISION NOT NULL,
    explanations_json JSONB,
    inference_latency_ms DOUBLE PRECISION NOT NULL,
    cache_hit BOOLEAN NOT NULL DEFAULT FALSE,
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS appeals (
    id UUID PRIMARY KEY,
    application_id UUID NOT NULL REFERENCES credit_applications(id),
    submitted_by UUID NOT NULL REFERENCES users(id),
    applicant_reason TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PENDING', 'IN_REVIEW', 'APPROVED', 'REJECTED')),
    reviewer_id UUID REFERENCES users(id),
    decision TEXT,
    reviewer_note TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id UUID PRIMARY KEY,
    trace_id TEXT NOT NULL,
    actor_id TEXT NOT NULL DEFAULT '',
    actor_email TEXT NOT NULL DEFAULT '',
    actor_role TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT NOT NULL DEFAULT '',
    details_json JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS model_registry (
    model_version TEXT PRIMARY KEY,
    model_name TEXT NOT NULL,
    architecture TEXT NOT NULL,
    role TEXT NOT NULL,
    metrics_json JSONB,
    fairness_gate_passed BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS drift_snapshots (
    id TEXT PRIMARY KEY,
    scenario TEXT NOT NULL,
    model_version TEXT NOT NULL,
    overall_psi DOUBLE PRECISION NOT NULL,
    score_drift_psi DOUBLE PRECISION NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('NORMAL', 'WARNING', 'CRITICAL')),
    retrain_recommended BOOLEAN NOT NULL DEFAULT FALSE,
    payload_json JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS canary_config (
    id INT PRIMARY KEY CHECK (id = 1),
    champion_version TEXT NOT NULL,
    challenger_version TEXT NOT NULL,
    canary_percent INT NOT NULL CHECK (canary_percent >= 0 AND canary_percent <= 100),
    updated_by TEXT NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_credit_applications_created_at ON credit_applications (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_credit_applications_created_by ON credit_applications (created_by, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_appeals_status_created_at ON appeals (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_drift_snapshots_created_at ON drift_snapshots (created_at DESC);
