-- SPDX-License-Identifier: Apache-2.0

-- UptimeFoundry Schema Migration 005: Persistent Control-Plane CA State, CRL, and Agent Task Queue

CREATE TABLE IF NOT EXISTS enrollment_tokens (
    token_hash TEXT PRIMARY KEY,
    environment_id TEXT NOT NULL,
    max_uses INTEGER NOT NULL DEFAULT 1,
    used_count INTEGER NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS enrolled_agents (
    agent_id TEXT PRIMARY KEY,
    host_fingerprint TEXT NOT NULL,
    environment_id TEXT NOT NULL DEFAULT '',
    last_seen_at TIMESTAMPTZ,
    tier INTEGER NOT NULL DEFAULT 0,
    health_status TEXT NOT NULL DEFAULT 'enrolled',
    capabilities JSONB NOT NULL DEFAULT '{}'::jsonb,
    drop_counters JSONB NOT NULL DEFAULT '{}'::jsonb,
    wal_bytes BIGINT NOT NULL DEFAULT 0,
    shed_level INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS agent_certificates (
    serial TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_certificates_agent_id ON agent_certificates(agent_id);

CREATE TABLE IF NOT EXISTS agent_tasks (
    task_id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    task_type TEXT NOT NULL,
    target TEXT NOT NULL,
    parameters JSONB NOT NULL DEFAULT '{}'::jsonb,
    approved_by TEXT NOT NULL,
    issued_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    dry_run BOOLEAN NOT NULL DEFAULT TRUE,
    signature TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending', -- 'pending', 'leased', 'completed', 'failed', 'expired'
    leased_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    attempts INTEGER NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_tasks_pending ON agent_tasks(agent_id, status, created_at);
