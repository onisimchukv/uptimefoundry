// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

// userRepository implements ports.UserRepository using PostgreSQL.
type userRepository struct {
	db *pgxpool.Pool
}

// NewUserRepository creates a new UserRepository instance.
func NewUserRepository(db *pgxpool.Pool, logger *slog.Logger) ports.UserRepository {
	return &userRepository{db: db}
}

// CreateUser creates a new user with the given email, password, and role.
func (r *userRepository) Create(ctx context.Context, email, password, role string) (*models.User, error) {
	// Generate a random user ID
	id, err := generateRandomString(24)
	if err != nil {
		return nil, err
	}
	
	// Hash the password
	passwordHash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	
	// Set timestamps
	created := time.Now()
	updated := time.Now()
	
	user := &models.User{
		ID:          id,
		Email:       email,
		PasswordHash: passwordHash,
		Role:        models.UserRole(role),
		Enabled:     true,
		CreatedAt:   created,
		UpdatedAt:   updated,
	}
	
	// Insert into database
	query := `
		INSERT INTO users (id, email, password_hash, first_name, last_name, role, enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE SET
			email = EXCLUDED.email,
			password_hash = EXCLUDED.password_hash,
			first_name = EXCLUDED.first_name,
			last_name = EXCLUDED.last_name,
			role = EXCLUDED.role,
			enabled = EXCLUDED.enabled,
			updated_at = EXCLUDED.updated_at
	`
	_, err = r.db.Exec(ctx, query,
		user.ID, user.Email, user.PasswordHash,
		user.FirstName, user.LastName, user.Role,
		user.Enabled, user.CreatedAt, user.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	
	return user, nil
}

// Get retrieves all users from the database.
func (r *userRepository) Get(ctx context.Context) ([]*models.User, error) {
	query := `
		SELECT id, email, password_hash, first_name, last_name, role, enabled, last_login_at, failed_logins, created_at, updated_at
		FROM users
	`
	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	
	var users []*models.User
	for rows.Next() {
		user := &models.User{}
		err := scanUserRow(rows, user)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	
	return users, rows.Err()
}

// GetUserByID retrieves a user by their ID.
func (r *userRepository) GetUserByID(ctx context.Context, id string) (*models.User, error) {
	query := `
		SELECT id, email, password_hash, first_name, last_name, role, enabled, last_login_at, failed_logins, created_at, updated_at
		FROM users WHERE id = $1
	`
	row := r.db.QueryRow(ctx, query, id)

	user := &models.User{}
	err := scanUser(row, user)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("user not found")
	}
	return user, err
}

// GetUserByEmail retrieves a user by their email address.
func (r *userRepository) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	query := `SELECT id, email, password_hash, first_name, last_name, role, enabled, last_login_at, failed_logins, created_at, updated_at FROM users WHERE email = $1`
	row := r.db.QueryRow(ctx, query, email)

	user := &models.User{}
	err := scanUser(row, user)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("user not found")
	}
	return user, err
}

// Authenticate validates user credentials and returns the user if authentication succeeds.
func (r *userRepository) Authenticate(ctx context.Context, email, password string) (*models.User, error) {
	query := `
		SELECT id, email, password_hash, first_name, last_name, role, enabled, last_login_at, failed_logins, created_at, updated_at
		FROM users WHERE email = $1 AND enabled = true
	`
	row := r.db.QueryRow(ctx, query, email)

	user := &models.User{}
	err := scanUser(row, user)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("invalid email or user not found")
	}
	if !user.Enabled {
		return nil, errors.New("user account is disabled")
	}

	// Verify password
	if !verifyPassword(password, user.PasswordHash) {
		user.FailedLogins++
		user.UpdatedAt = time.Now()
		// Update failed logins count
		_, _ = r.db.Exec(ctx, `UPDATE users SET failed_logins = $1, updated_at = $2 WHERE id = $3`,
			user.FailedLogins, user.UpdatedAt, user.ID)
		return nil, errors.New("invalid password")
	}

	user.FailedLogins = 0
	user.LastLoginAt = &user.UpdatedAt
	user.UpdatedAt = time.Now()
	_, _ = r.db.Exec(context.Background(), `UPDATE users SET failed_logins = $1, last_login_at = $2, updated_at = $3 WHERE id = $4`,
		user.FailedLogins, user.LastLoginAt, user.UpdatedAt, user.ID)

	return user, nil
}

// UpdateAuthToken updates the global auth token for API authentication.
func (r *userRepository) UpdateAuthToken(ctx context.Context, userID string, token string) error {
	query := `UPDATE global_settings SET value = $1, updated_at = NOW() WHERE key = $2`
	_, err := r.db.Exec(ctx, query, token, "auth_token")
	return err
}

// UpdateUserPassword updates the password hash for a user.
func (r *userRepository) UpdateUserPassword(ctx context.Context, id, newPassword string) error {
	hashedPassword, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	query := `UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`
	_, err = r.db.Exec(ctx, query, hashedPassword, id)
	return err
}

// DeleteUser removes a user from the database.
func (r *userRepository) DeleteUser(ctx context.Context, id string) error {
	query := `DELETE FROM users WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id)
	return err
}

// GetAuthToken retrieves the global auth token for API authentication.
func (r *userRepository) GetAuthToken(ctx context.Context) (string, error) {
	query := `SELECT auth_token FROM global_settings WHERE key = 'auth_token' LIMIT 1`
	var token string
	err := r.db.QueryRow(ctx, query).Scan(&token)
	if err != nil {
		return "", err
	}
	return token, nil
}

// scanUserRow scans a database row (from a pgx.Rows) into a User struct.
func scanUserRow(rows pgx.Rows, user *models.User) error {
	return rows.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FirstName,
		&user.LastName,
		&user.Role,
		&user.Enabled,
		&user.LastLoginAt,
		&user.FailedLogins,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
}

// scanUser scans a database row into a User struct.
func scanUser(row pgx.Row, user *models.User) error {
	return row.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FirstName,
		&user.LastName,
		&user.Role,
		&user.Enabled,
		&user.LastLoginAt,
		&user.FailedLogins,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
}
