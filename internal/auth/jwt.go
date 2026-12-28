// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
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

// refreshEntry stores user metadata for an issued refresh token.
type refreshEntry struct {
	userID    string
	role      string
	expiresAt time.Time
}

// JWTManager handles JWT token generation and validation
type JWTManager struct {
	publicKey     *rsa.PublicKey
	privateKey    *rsa.PrivateKey
	keyID         string
	refreshTokens map[string]refreshEntry
	mu            sync.RWMutex
}

// NewJWTManager creates a new JWT manager with RSA keys
func NewJWTManager() (*JWTManager, error) {
	// Generate RSA key pair (2048-bit)
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RSA key: %w", err)
	}

	publicKey := &privateKey.PublicKey
	keyID, err := generateKeyID()
	if err != nil {
		return nil, fmt.Errorf("failed to generate key id: %w", err)
	}

	return &JWTManager{
		publicKey:     publicKey,
		privateKey:    privateKey,
		keyID:         keyID,
		refreshTokens: make(map[string]refreshEntry),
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

	// Generate refresh token (random string) and track it for rotation
	refreshToken, err := generateRandomToken(64)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	j.mu.Lock()
	j.refreshTokens[refreshToken] = refreshEntry{
		userID:    userID,
		role:      role,
		expiresAt: time.Now().UTC().Add(7 * 24 * time.Hour),
	}
	j.mu.Unlock()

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

// RefreshToken exchanges a valid issued refresh token for a new token pair (with rotation).
func (j *JWTManager) RefreshToken(refreshToken string) (*JWTToken, error) {
	if refreshToken == "" {
		return nil, errors.New("refresh token required")
	}

	j.mu.Lock()
	entry, ok := j.refreshTokens[refreshToken]
	if ok {
		delete(j.refreshTokens, refreshToken)
	}
	j.mu.Unlock()

	if !ok {
		return nil, errors.New("invalid refresh token")
	}
	if time.Now().UTC().After(entry.expiresAt) {
		return nil, errors.New("refresh token has expired")
	}

	return j.GenerateToken(entry.userID, entry.role, 15*time.Minute)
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
	header := map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": j.keyID,
	}

	headerJSON, err := marshalJSON(header)
	if err != nil {
		return "", fmt.Errorf("failed to marshal header: %w", err)
	}
	claimsJSON, err := marshalJSON(claims)
	if err != nil {
		return "", fmt.Errorf("failed to marshal claims: %w", err)
	}

	headerEncoded := base64URLEncode(headerJSON)
	claimsEncoded := base64URLEncode(claimsJSON)

	signature, err := j.signToken(headerEncoded, claimsEncoded)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s.%s.%s", headerEncoded, claimsEncoded, base64URLEncode(signature)), nil
}

// decodeToken decodes and validates a JWT token
func (j *JWTManager) decodeToken(tokenString string) (*JWTClaims, error) {
	parts := splitToken(tokenString)
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}

	// Validate header algorithm
	headerJSON, err := base64URLDecode(parts[0])
	if err != nil {
		return nil, fmt.Errorf("failed to decode header: %w", err)
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := unmarshalJSON(headerJSON, &header); err != nil {
		return nil, fmt.Errorf("failed to parse header: %w", err)
	}
	if header.Alg != "RS256" {
		return nil, fmt.Errorf("unsupported signing algorithm: %s", header.Alg)
	}

	// Verify RS256 signature against signing input
	sigBytes, err := base64URLDecode(parts[2])
	if err != nil {
		return nil, fmt.Errorf("failed to decode signature: %w", err)
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(j.publicKey, crypto.SHA256, hash[:], sigBytes); err != nil {
		return nil, errors.New("invalid token signature")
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

	return &claims, nil
}

// signToken signs the token parts using RS256 (PKCS#1 v1.5 with SHA-256).
func (j *JWTManager) signToken(headerEncoded, claimsEncoded string) ([]byte, error) {
	message := headerEncoded + "." + claimsEncoded
	hash := sha256.Sum256([]byte(message))
	return rsa.SignPKCS1v15(rand.Reader, j.privateKey, crypto.SHA256, hash[:])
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

// base64URLDecode decodes from unpadded base64 URL-safe format
func base64URLDecode(encoded string) ([]byte, error) {
	encoded = strings.TrimRight(encoded, "=")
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
