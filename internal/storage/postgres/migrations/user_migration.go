// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"log/slog"
)

// MigrateUsersTable ensures the users table exists without seeding any default credentials.
// The canonical schema is managed via migrations/004_users.sql.
func MigrateUsersTable(ctx context.Context, db *sql.DB, logger *slog.Logger) error {
	const query = `
	CREATE TABLE IF NOT EXISTS users (
		id              TEXT PRIMARY KEY,
		email           TEXT UNIQUE NOT NULL,
		password_hash   TEXT NOT NULL,
		first_name      TEXT NOT NULL DEFAULT '',
		last_name       TEXT NOT NULL DEFAULT '',
		role            VARCHAR(32) NOT NULL DEFAULT 'viewer',
		enabled         BOOLEAN NOT NULL DEFAULT TRUE,
		last_login_at   TIMESTAMPTZ,
		failed_logins   INT NOT NULL DEFAULT 0,
		created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);`
	if _, err := db.ExecContext(ctx, query); err != nil {
		return err
	}
	if logger != nil {
		logger.Info("verified users table schema (no default password seeded)")
	}
	return nil
}
