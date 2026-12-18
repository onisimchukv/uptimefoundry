// SPDX-License-Identifier: Apache-2.0

package models

import (
	"time"
)

// User represents a system user with authentication credentials.
type User struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	PasswordHash  string    `json:"-"` // Never exposed in JSON
	FirstName     string    `json:"first_name,omitempty"`
	LastName      string    `json:"last_name,omitempty"`
	Role          UserRole  `json:"role"`
	Enabled       bool      `json:"enabled"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	FailedLogins  int        `json:"failed_logins"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// UserRole defines permission levels in the system.
type UserRole string

const (
	RoleAdmin    UserRole = "admin"
	RoleOperator UserRole = "operator"
	RoleViewer   UserRole = "viewer"
)

// UserStatus represents the current state of a user.
type UserStatus string

const (
	StatusActive   UserStatus = "active"
	StatusDisabled UserStatus = "disabled"
)
