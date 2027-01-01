// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"testing"
	"time"
)

func TestNewJWTManager(t *testing.T) {
	// Test that JWT manager can be created
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	if manager == nil {
		t.Fatal("JWT manager is nil")
	}
}

func TestGenerateToken(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Test token generation
	token, err := manager.GenerateToken("user-123", "operator", 15*time.Minute)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}

	if token == nil {
		t.Fatal("Token is nil")
	}

	if token.Token == "" {
		t.Error("Token is empty")
	}

	if token.ExpiresAt.IsZero() {
		t.Error("Token expiration is zero")
	}

	if token.UserID != "user-123" {
		t.Errorf("Expected user ID 'user-123', got '%s'", token.UserID)
	}

	if token.Role != "operator" {
		t.Errorf("Expected role 'operator', got '%s'", token.Role)
	}
}

func TestValidateToken(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Generate a valid token
	token, err := manager.GenerateToken("user-123", "operator", 15*time.Minute)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}

	// Validate the token
	claims, err := manager.ValidateToken(token.Token)
	if err != nil {
		t.Fatalf("Failed to validate token: %v", err)
	}

	if claims.UserID != "user-123" {
		t.Errorf("Expected user ID 'user-123', got '%s'", claims.UserID)
	}

	if claims.Role != "operator" {
		t.Errorf("Expected role 'operator', got '%s'", claims.Role)
	}
}

func TestValidateExpiredToken(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Generate a token with past expiration
	token, err := manager.GenerateToken("user-123", "operator", -1*time.Hour)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}

	// Validate should fail for expired token
	_, err = manager.ValidateToken(token.Token)
	if err == nil {
		t.Error("Expected error for expired token, got nil")
	}
}

func TestValidateInvalidToken(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Try to validate an invalid token
	_, err = manager.ValidateToken("invalid.token.here")
	if err == nil {
		t.Error("Expected error for invalid token, got nil")
	}
}

func TestExtractTokenFromRequest(t *testing.T) {
	// Test valid authorization header
	token, err := ExtractTokenFromRequest("Bearer eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9")
	if err != nil {
		t.Errorf("Failed to extract valid token: %v", err)
	} else if token != "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9" { //nolint:gosec // G101: fixed JWT header fixture, not a credential
		t.Errorf("Expected token, got '%s'", token)
	}

	// Test missing authorization header
	_, err = ExtractTokenFromRequest("")
	if err == nil {
		t.Error("Expected error for missing authorization header")
	}

	// Test invalid authorization header format
	_, err = ExtractTokenFromRequest("InvalidHeader")
	if err == nil {
		t.Error("Expected error for invalid authorization header format")
	}
}

func TestRefreshToken(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Test with empty refresh token
	_, err = manager.RefreshToken("")
	if err == nil {
		t.Error("Expected error for empty refresh token")
	}

	// Test with invalid refresh token
	if _, err := manager.RefreshToken("invalid-refresh-token"); err == nil {
		t.Error("Expected error for invalid refresh token, got nil")
	}

	// Test with valid issued refresh token
	initial, err := manager.GenerateToken("user-123", "operator", 15*time.Minute)
	if err != nil {
		t.Fatalf("Failed to generate initial token: %v", err)
	}
	token, err := manager.RefreshToken(initial.RefreshToken)
	if err != nil {
		t.Fatalf("Failed to refresh token: %v", err)
	}

	if token == nil {
		t.Fatal("Refreshed token is nil")
	}

	if token.Token == "" {
		t.Error("Refreshed token is empty")
	}
	if token.UserID != "user-123" || token.Role != "operator" {
		t.Errorf("Expected preserved identity user-123/operator, got %s/%s", token.UserID, token.Role)
	}

	// Reusing rotated refresh token must fail
	if _, err := manager.RefreshToken(initial.RefreshToken); err == nil {
		t.Error("Expected error when reusing rotated refresh token, got nil")
	}
}

func TestJWTTokenStructure(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	token, err := manager.GenerateToken("user-456", "admin", 30*time.Minute)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}

	// Check token structure
	if token.Token == "" {
		t.Error("Token is empty")
	}

	if token.RefreshToken == "" {
		t.Error("Refresh token is empty")
	}

	if token.ExpiresAt.IsZero() {
		t.Error("Token expiration is zero")
	}

	if token.UserID != "user-456" {
		t.Errorf("Expected user ID 'user-456', got '%s'", token.UserID)
	}

	if token.Role != "admin" {
		t.Errorf("Expected role 'admin', got '%s'", token.Role)
	}

	// Check expiration is in the future
	if !token.ExpiresAt.After(time.Now()) {
		t.Error("Token expiration should be in the future")
	}
}

func TestTokenExpiryDuration(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Test different expiry durations
	testCases := []struct {
		name     string
		duration time.Duration
		expected time.Duration
	}{
		{"15 minutes", 15 * time.Minute, 15 * time.Minute},
		{"1 hour", 1 * time.Hour, 1 * time.Hour},
		{"24 hours", 24 * time.Hour, 24 * time.Hour},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			token, err := manager.GenerateToken("user-789", "operator", tc.duration)
			if err != nil {
				t.Fatalf("Failed to generate token: %v", err)
			}

			// Check that expiration is approximately correct
			expectedExpiry := time.Now().Add(tc.expected)
			if token.ExpiresAt.Before(expectedExpiry.Add(-1*time.Second)) ||
				token.ExpiresAt.After(expectedExpiry.Add(1*time.Second)) {
				t.Errorf("Expected expiration around %v, got %v", expectedExpiry, token.ExpiresAt)
			}
		})
	}
}

func TestRoleValidation(t *testing.T) {
	manager, err := NewJWTManager()
	if err != nil {
		t.Fatalf("Failed to create JWT manager: %v", err)
	}

	// Test different roles
	roles := []string{"admin", "operator", "viewer"}

	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			token, err := manager.GenerateToken("user-test", role, 15*time.Minute)
			if err != nil {
				t.Fatalf("Failed to generate token: %v", err)
			}

			claims, err := manager.ValidateToken(token.Token)
			if err != nil {
				t.Fatalf("Failed to validate token: %v", err)
			}

			if claims.Role != role {
				t.Errorf("Expected role '%s', got '%s'", role, claims.Role)
			}
		})
	}
}

func BenchmarkGenerateToken(b *testing.B) {
	manager, err := NewJWTManager()
	if err != nil {
		b.Fatalf("Failed to create JWT manager: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := manager.GenerateToken("user-bench", "operator", 15*time.Minute)
		if err != nil {
			b.Fatalf("Failed to generate token: %v", err)
		}
	}
}

func BenchmarkValidateToken(b *testing.B) {
	manager, err := NewJWTManager()
	if err != nil {
		b.Fatalf("Failed to create JWT manager: %v", err)
	}

	token, err := manager.GenerateToken("user-bench", "operator", 15*time.Minute)
	if err != nil {
		b.Fatalf("Failed to generate token: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := manager.ValidateToken(token.Token)
		if err != nil {
			b.Fatalf("Failed to validate token: %v", err)
		}
	}
}

func TestPersistentJWTKeyFile(t *testing.T) {
	keyPath := t.TempDir() + "/jwt_rsa.pem"

	m1, err := NewJWTManagerWithKeyFile(keyPath)
	if err != nil {
		t.Fatalf("create persistent manager 1: %v", err)
	}
	tok, err := m1.GenerateToken("user-persist", "admin", 15*time.Minute)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	// Reload from the same key file and verify previously issued token still validates
	m2, err := NewJWTManagerWithKeyFile(keyPath)
	if err != nil {
		t.Fatalf("create persistent manager 2: %v", err)
	}
	claims, err := m2.ValidateToken(tok.Token)
	if err != nil {
		t.Fatalf("expected token from previous manager to validate after reload: %v", err)
	}
	if claims.UserID != "user-persist" || claims.Role != "admin" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}
