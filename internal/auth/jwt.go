// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// JWTToken represents a JWT token with claims
type JWTToken struct {
	Token        string
	RefreshToken string
	ExpiresAt    time.Time
	UserID       string
	Role         string
}

// JWTClaims represents the claims in a JWT token
type JWTClaims struct {
	UserID    string `json:"user_id"`
	Role      string `json:"role"`
	IssuedAt  time.Time `json:"iat"`
	ExpiresAt time.Time `json:"exp"`
}

// User represents a user in the system
type User struct {
	ID              string
	Email           string
	PasswordHash    string
	Role            UserRole
	Enabled         bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// UserRole represents a user role
type UserRole string

const (
	RoleAdmin    UserRole = "admin"
	RoleOperator UserRole = "operator"
	RoleViewer   UserRole = "viewer"
)

// JWTManager handles JWT token generation and validation
type JWTManager struct {
	publicKey  *rsa.PublicKey
	privateKey *rsa.PrivateKey
	keyID      string
}

// NewJWTManager creates a new JWT manager with RSA keys
func NewJWTManager() (*JWTManager, error) {
	// Generate RSA key pair (2048-bit)
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RSA key: %w", err)
	}

	publicKey := &privateKey.PublicKey
	keyID, _ := generateKeyID()

	return &JWTManager{
		publicKey:  publicKey,
		privateKey: privateKey,
		keyID:      keyID,
	}, nil
}

// GenerateToken creates a new JWT token
func (j *JWTManager) GenerateToken(userID, role string, expiresIn time.Duration) (*JWTToken, error) {
	claims := &JWTClaims{
		UserID:    userID,
		Role:      role,
		IssuedAt:  time.Now().UTC(),
		ExpiresAt: time.Now().UTC().Add(expiresIn),
	}

	tokenString, err := j.encodeToken(claims)
	if err != nil {
		return nil, fmt.Errorf("failed to encode token: %w", err)
	}

	// Generate refresh token (random string)
	refreshToken, err := generateRandomToken(64)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &JWTToken{
		Token:        tokenString,
		RefreshToken: refreshToken,
		ExpiresAt:    claims.ExpiresAt,
		UserID:       userID,
		Role:         role,
	}, nil
}

// GenerateTokenForUser creates a JWT token for a given user
func GenerateTokenForUser(user *User) (*JWTToken, error) {
	manager, err := NewJWTManager()
	if err != nil {
		return nil, err
	}
	
	return manager.GenerateToken(user.ID, string(user.Role), 15*time.Minute)
}

// ValidateToken validates a JWT token and returns claims
func (j *JWTManager) ValidateToken(tokenString string) (*JWTClaims, error) {
	claims, err := j.decodeToken(tokenString)
	if err != nil {
		return nil, err
	}

	// Check expiration
	if time.Now().UTC().After(claims.ExpiresAt) {
		return nil, errors.New("token has expired")
	}

	return claims, nil
}

// RefreshToken refreshes an expired token using the refresh token
func (j *JWTManager) RefreshToken(refreshToken string) (*JWTToken, error) {
	if refreshToken == "" {
		return nil, errors.New("refresh token required")
	}

	// In production, validate refresh token against database/storage
	// For now, assume it's valid

	userID := "user-" + generateRandomString(16)
	role := "operator" // Default role, should be fetched from storage

	return j.GenerateToken(userID, role, 15*time.Minute)
}

// ExtractTokenFromRequest extracts JWT token from request headers
func ExtractTokenFromRequest(authHeader string) (string, error) {
	if authHeader == "" {
		return "", errors.New("missing authorization header")
	}

	parts := splitAuthHeader(authHeader)
	if len(parts) != 2 || parts[0] != "Bearer" {
		return "", errors.New("invalid authorization header format")
	}

	return parts[1], nil
}

// generateKeyID generates a unique key ID
func generateKeyID() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(bytes), nil
}

// generateRandomToken generates a random token string
func generateRandomToken(length int) (string, error) {
	bytes := make([]byte, length/2+1)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", bytes), nil
}

// generateRandomString generates a random string
func generateRandomString(length int) string {
	bytes := make([]byte, length)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// encodeToken encodes claims to a JWT token string
func (j *JWTManager) encodeToken(claims *JWTClaims) (string, error) {
	// Create header
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
		"kid": j.keyID,
	}

	// Encode header and claims
	headerEncoded := base64URLEncode(marshalJSON(header))
	claimsEncoded := base64URLEncode(marshalJSON(claims))

	// Sign the token
	signature, err := j.signToken(headerEncoded, claimsEncoded)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s.%s.%s", headerEncoded, claimsEncoded, signature), nil
}

// decodeToken decodes and validates a JWT token
func (j *JWTManager) decodeToken(tokenString string) (*JWTClaims, error) {
	parts := splitToken(tokenString)
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}

	// Decode claims
	claimsJSON, err := base64URLDecode(parts[1])
	if err != nil {
		return nil, fmt.Errorf("failed to decode claims: %w", err)
	}

	var claims JWTClaims
	if err := unmarshalJSON(claimsJSON, &claims); err != nil {
		return nil, fmt.Errorf("failed to parse claims: %w", err)
	}

	// Verify signature
	expectedSignature, err := j.signToken(parts[0], parts[1])
	if err != nil {
		return nil, fmt.Errorf("failed to verify signature: %w", err)
	}

	if parts[2] != string(expectedSignature) {
		return nil, errors.New("invalid token signature")
	}

	return &claims, nil
}

// signToken signs the token parts
func (j *JWTManager) signToken(headerEncoded, claimsEncoded string) ([]byte, error) {
	// Create message
	message := fmt.Sprintf("%s.%s", headerEncoded, claimsEncoded)

	// Hash the message
	hash := sha256.Sum256([]byte(message))

	// Sign with RSA-PSS
	signature, err := rsa.SignPSS(rand.Reader, j.privateKey, sha256.New(), hash, &rsa.PSSOptions{
		SaltLength: rsa.PSSSaltLengthAuto,
	})
	if err != nil {
		return nil, err
	}

	return signature, nil
}

// splitAuthHeader splits authorization header
func splitAuthHeader(header string) []string {
	parts := make([]string, 0, 2)
	start := 0
	for i := 0; i < len(header); i++ {
		if header[i] == ' ' {
			parts = append(parts, header[start:i])
			start = i + 1
		}
	}
	if start < len(header) {
		parts = append(parts, header[start:])
	}
	return parts
}

// splitToken splits JWT token into parts
func splitToken(token string) []string {
	parts := make([]string, 0, 3)
	start := 0
	for i := 0; i < len(token); i++ {
		if token[i] == '.' {
			parts = append(parts, token[start:i])
			start = i + 1
		}
	}
	if start < len(token) {
		parts = append(parts, token[start:])
	}
	return parts
}

// base64URLEncode encodes to base64 URL-safe format
func base64URLEncode(data []byte) string {
	encoded := base64.RawURLEncoding.EncodeToString(data)
	return encoded
}

// base64URLDecode decodes from base64 URL-safe format
func base64URLDecode(encoded string) ([]byte, error) {
	// Add padding if needed
	padding := 0
	switch len(encoded) % 4 {
	case 2:
		padding = 2
	case 3:
		padding = 3
	}
	if padding > 0 {
		encoded += string(make([]byte, padding))
	}

	return base64.RawURLEncoding.DecodeString(encoded)
}

// marshalJSON marshals data to JSON
func marshalJSON(data interface{}) ([]byte, error) {
	return json.Marshal(data)
}

// unmarshalJSON unmarshals JSON to data
func unmarshalJSON(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}
