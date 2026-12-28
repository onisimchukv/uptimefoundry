// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RefreshTokenRepository persists SHA-256-hashed refresh tokens in PostgreSQL.
type RefreshTokenRepository struct {
	pool *pgxpool.Pool
}

// NewRefreshTokenRepository creates a PostgreSQL-backed refresh token store.
func NewRefreshTokenRepository(pool *pgxpool.Pool) *RefreshTokenRepository {
	return &RefreshTokenRepository{pool: pool}
}

// Save stores a hashed refresh token with its owning user, role, and expiry.
func (r *RefreshTokenRepository) Save(ctx context.Context, tokenHash, userID, role string, expiresAt time.Time) error {
	const q = `
		INSERT INTO refresh_tokens (token_hash, user_id, role, expires_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (token_hash) DO UPDATE SET
			user_id = EXCLUDED.user_id,
			role = EXCLUDED.role,
			expires_at = EXCLUDED.expires_at
	`
	if _, err := r.pool.Exec(ctx, q, tokenHash, userID, role, expiresAt); err != nil {
		return fmt.Errorf("save refresh token: %w", err)
	}
	return nil
}

// Consume atomically deletes and returns a refresh token record for single-use rotation.
func (r *RefreshTokenRepository) Consume(ctx context.Context, tokenHash string) (string, string, time.Time, bool, error) {
	const q = `
		DELETE FROM refresh_tokens
		WHERE token_hash = $1
		RETURNING user_id, role, expires_at
	`
	var (
		userID    string
		role      string
		expiresAt time.Time
	)
	err := r.pool.QueryRow(ctx, q, tokenHash).Scan(&userID, &role, &expiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", time.Time{}, false, nil
		}
		return "", "", time.Time{}, false, fmt.Errorf("consume refresh token: %w", err)
	}
	return userID, role, expiresAt, true, nil
}
