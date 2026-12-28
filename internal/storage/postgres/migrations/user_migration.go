// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math/rand"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// generateRandomString generates a random string of the given length.
func generateRandomString(length int) (string, error) {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	return string(b), nil
}

// hashPassword hashes a password using bcrypt.
func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(bytes), nil
}

// MigrateUsersTable creates the users table if it doesn't exist.
func MigrateUsersTable(ctx context.Context, db *sql.DB, logger *slog.Logger) error {
	query := `
	CREATE TABLE IF NOT EXISTS users (
		id              TEXT PRIMARY KEY,
		email           TEXT UNIQUE NOT NULL,
		password_hash   TEXT NOT NULL,
		first_name      TEXT,
		last_name       TEXT,
		role            TEXT NOT NULL DEFAULT 'viewer',
		enabled         BOOLEAN NOT NULL DEFAULT true,
		last_login_at   TIMESTAMP WITH TIME ZONE,
		failed_logins   INTEGER NOT NULL DEFAULT 0,
		created_at      TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
		updated_at      TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
	)
	`
	_, err := db.ExecContext(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to create users table: %w", err)
	}

	logger.Info("users table ensured", slog.String("table", "users"))
	return nil
}

// EnsureIndexesForUsers creates indexes for the users table.
func EnsureIndexesForUsers(ctx context.Context, db *sql.DB, logger *slog.Logger) error {
	// Index on email for faster lookups
	emailQuery := `
	CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_users_email
	ON users (email)
	`
	_, err := db.ExecContext(ctx, emailQuery)
	if err != nil {
		return fmt.Errorf("failed to create email index: %w", err)
	}

	logger.Info("email index created", slog.String("index", "idx_users_email"))
	return nil
}

// CreateDefaultAdmin creates a default admin user if none exists.
func CreateDefaultAdmin(ctx context.Context, db *sql.DB, logger *slog.Logger) error {
	// Check if any users exist
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
	if err != nil {
		return fmt.Errorf("failed to count users: %w", err)
	}
	if count > 0 {
		logger.Info("users already exist, skipping default admin creation")
		return nil
	}

	// Create default admin user
	id, err := generateRandomString(24)
	if err != nil {
		return fmt.Errorf("failed to generate user ID: %w", err)
	}

	hashedPassword, err := hashPassword("admin123") // Change this in production!
	if err != nil {
		return err
	}

	created := time.Now()
	updated := time.Now()

	query := `
		INSERT INTO users (id, email, password_hash, first_name, last_name, role, enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`
	_, err = db.ExecContext(ctx, query,
		id,
		"admin@uptimefoundry.local",
		hashedPassword,
		"System",
		"Administrator",
		"admin",
		true,
		created,
		updated,
	)
	if err != nil {
		return fmt.Errorf("failed to create default admin: %w", err)
	}

	logger.Info("default admin user created",
		slog.String("email", "admin@uptimefoundry.local"),
		slog.String("role", "admin"))
	return nil
}
