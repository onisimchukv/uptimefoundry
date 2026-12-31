-- SPDX-License-Identifier: Apache-2.0

-- UptimeFoundry Schema Migration 004: Users Table (no default password seeded)
-- To bootstrap an initial administrator on a fresh install, set both
-- UPTIMEFOUNDRY_BOOTSTRAP_ADMIN_EMAIL and UPTIMEFOUNDRY_BOOTSTRAP_ADMIN_PASSWORD.

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    first_name TEXT NOT NULL DEFAULT '',
    last_name TEXT NOT NULL DEFAULT '',
    role VARCHAR(32) NOT NULL DEFAULT 'viewer',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_login_at TIMESTAMPTZ,
    failed_logins INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);
