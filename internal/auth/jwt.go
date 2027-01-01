// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// JWTToken represents a JWT token with claims.
type JWTToken struct {
	Token        string
	RefreshToken string
	ExpiresAt    time.Time
	UserID       string
	Role         string
}

// JWTClaims represents the claims in a JWT token.
type JWTClaims struct {
	UserID    string    `json:"user_id"`
	Role      string    `json:"role"`
	IssuedAt  time.Time `json:"iat"`
	ExpiresAt time.Time `json:"exp"`
}

// User represents a user in the system.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         UserRole
	Enabled      bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// UserRole represents a user role.
type UserRole string

const (
	RoleAdmin    UserRole = "admin"
	RoleOperator UserRole = "operator"
	RoleViewer   UserRole = "viewer"
)

// RefreshTokenStore persists SHA-256-hashed refresh tokens for rotation across restarts.
type RefreshTokenStore interface {
	Save(ctx context.Context, tokenHash, userID, role string, expiresAt time.Time) error
	Consume(ctx context.Context, tokenHash string) (userID, role string, expiresAt time.Time, found bool, err error)
}

type refreshEntry struct {
	userID    string
	role      string
	expiresAt time.Time
}

// JWTManager handles RS256 JWT token generation, validation, and rotating refresh tokens.
type JWTManager struct {
	publicKey     *rsa.PublicKey
	privateKey    *rsa.PrivateKey
	keyID         string
	accessTTL     time.Duration
	refreshTTL    time.Duration
	refreshStore  RefreshTokenStore
	refreshTokens map[string]refreshEntry // in-memory fallback when refreshStore is nil
	mu            sync.RWMutex
}

// NewJWTManager creates a new JWT manager with a freshly generated 2048-bit RSA key pair.
func NewJWTManager() (*JWTManager, error) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RSA key: %w", err)
	}
	return NewJWTManagerFromKey(privateKey)
}

// NewJWTManagerFromKey creates a JWTManager using an existing RSA private key.
func NewJWTManagerFromKey(privateKey *rsa.PrivateKey) (*JWTManager, error) {
	if privateKey == nil {
		return nil, errors.New("rsa private key must not be nil")
	}
	keyID, err := generateKeyID()
	if err != nil {
		return nil, fmt.Errorf("failed to generate key id: %w", err)
	}
	return &JWTManager{
		publicKey:     &privateKey.PublicKey,
		privateKey:    privateKey,
		keyID:         keyID,
		accessTTL:     15 * time.Minute,
		refreshTTL:    7 * 24 * time.Hour,
		refreshTokens: make(map[string]refreshEntry),
	}, nil
}

// NewJWTManagerWithKeyFile loads an RSA private key from path or generates and persists one (0600).
func NewJWTManagerWithKeyFile(path string) (*JWTManager, error) {
	key, err := LoadOrCreateRSAKey(path)
	if err != nil {
		return nil, err
	}
	return NewJWTManagerFromKey(key)
}

// LoadOrCreateRSAKey loads a PKCS#8 or PKCS#1 PEM RSA private key from path, or generates and saves a new 2048-bit key.
func LoadOrCreateRSAKey(path string) (*rsa.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("jwt key path must not be empty")
	}
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // G304: JWT key path is operator-configured
		block, _ := pem.Decode(data)
		if block == nil {
			return nil, fmt.Errorf("invalid pem in jwt key file %s", path)
		}
		if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			rsaKey, ok := key.(*rsa.PrivateKey)
			if !ok {
				return nil, fmt.Errorf("jwt key file %s does not contain an RSA key", path)
			}
			return rsaKey, nil
		}
		if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
			return rsaKey, nil
		}
		return nil, fmt.Errorf("failed to parse RSA private key from %s", path)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read jwt key file %s: %w", path, err)
	}

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate RSA key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("marshal RSA key: %w", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create jwt key directory: %w", err)
	}
	if err := os.WriteFile(path, pemBytes, 0600); err != nil {
		return nil, fmt.Errorf("write jwt key file %s: %w", path, err)
	}
	return privateKey, nil
}

// SetRefreshTokenStore configures a persistent store (e.g. PostgreSQL) for refresh token rotation.
func (j *JWTManager) SetRefreshTokenStore(store RefreshTokenStore) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.refreshStore = store
}

// SetTokenTTLs overrides the default access and refresh token lifetimes.
func (j *JWTManager) SetTokenTTLs(accessTTL, refreshTTL time.Duration) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if accessTTL > 0 {
		j.accessTTL = accessTTL
	}
	if refreshTTL > 0 {
		j.refreshTTL = refreshTTL
	}
}

// AccessTTL returns the configured access token lifetime.
func (j *JWTManager) AccessTTL() time.Duration {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.accessTTL
}

// GenerateToken creates a new RS256 JWT token pair.
func (j *JWTManager) GenerateToken(userID, role string, expiresIn time.Duration) (*JWTToken, error) {
	return j.GenerateTokenContext(context.Background(), userID, role, expiresIn)
}

// GenerateTokenContext creates a new RS256 JWT token pair and persists the hashed refresh token.
func (j *JWTManager) GenerateTokenContext(ctx context.Context, userID, role string, expiresIn time.Duration) (*JWTToken, error) {
	now := time.Now().UTC()
	claims := &JWTClaims{
		UserID:    userID,
		Role:      role,
		IssuedAt:  now,
		ExpiresAt: now.Add(expiresIn),
	}

	tokenString, err := j.encodeToken(claims)
	if err != nil {
		return nil, fmt.Errorf("failed to encode token: %w", err)
	}

	refreshToken, err := generateRandomToken(64)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}
	tokenHash := hashToken(refreshToken)

	j.mu.RLock()
	store := j.refreshStore
	refreshTTL := j.refreshTTL
	j.mu.RUnlock()
	if refreshTTL <= 0 {
		refreshTTL = 7 * 24 * time.Hour
	}
	refreshExpires := now.Add(refreshTTL)

	if store != nil {
		if err := store.Save(ctx, tokenHash, userID, role, refreshExpires); err != nil {
			return nil, fmt.Errorf("persist refresh token: %w", err)
		}
	} else {
		j.mu.Lock()
		for h, entry := range j.refreshTokens {
			if now.After(entry.expiresAt) {
				delete(j.refreshTokens, h)
			}
		}
		j.refreshTokens[tokenHash] = refreshEntry{
			userID:    userID,
			role:      role,
			expiresAt: refreshExpires,
		}
		j.mu.Unlock()
	}

	return &JWTToken{
		Token:        tokenString,
		RefreshToken: refreshToken,
		ExpiresAt:    claims.ExpiresAt,
		UserID:       userID,
		Role:         role,
	}, nil
}

// GenerateTokenForUser creates a JWT token for a given user (helper for tests/one-off usage).
func GenerateTokenForUser(user *User) (*JWTToken, error) {
	manager, err := NewJWTManager()
	if err != nil {
		return nil, err
	}
	return manager.GenerateToken(user.ID, string(user.Role), 15*time.Minute)
}

// ValidateToken validates an RS256 JWT token and returns claims.
func (j *JWTManager) ValidateToken(tokenString string) (*JWTClaims, error) {
	claims, err := j.decodeToken(tokenString)
	if err != nil {
		return nil, err
	}
	if time.Now().UTC().After(claims.ExpiresAt) {
		return nil, errors.New("token has expired")
	}
	return claims, nil
}

// RefreshToken exchanges a valid issued refresh token for a new token pair (with single-use rotation).
func (j *JWTManager) RefreshToken(refreshToken string) (*JWTToken, error) {
	return j.RefreshTokenContext(context.Background(), refreshToken)
}

// RefreshTokenContext exchanges a valid issued refresh token for a new token pair (with single-use rotation).
func (j *JWTManager) RefreshTokenContext(ctx context.Context, refreshToken string) (*JWTToken, error) {
	if refreshToken == "" {
		return nil, errors.New("refresh token required")
	}
	tokenHash := hashToken(refreshToken)

	j.mu.RLock()
	store := j.refreshStore
	accessTTL := j.accessTTL
	j.mu.RUnlock()
	if accessTTL <= 0 {
		accessTTL = 15 * time.Minute
	}

	var (
		userID    string
		role      string
		expiresAt time.Time
		found     bool
		err       error
	)
	if store != nil {
		userID, role, expiresAt, found, err = store.Consume(ctx, tokenHash)
		if err != nil {
			return nil, fmt.Errorf("consume refresh token: %w", err)
		}
	} else {
		j.mu.Lock()
		entry, ok := j.refreshTokens[tokenHash]
		if ok {
			delete(j.refreshTokens, tokenHash)
			userID, role, expiresAt, found = entry.userID, entry.role, entry.expiresAt, true
		}
		j.mu.Unlock()
	}

	if !found {
		return nil, errors.New("invalid refresh token")
	}
	if time.Now().UTC().After(expiresAt) {
		return nil, errors.New("refresh token has expired")
	}

	return j.GenerateTokenContext(ctx, userID, role, accessTTL)
}

// ExtractTokenFromRequest extracts JWT token from Authorization header.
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

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func generateKeyID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func generateRandomToken(length int) (string, error) {
	b := make([]byte, length/2+1)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (j *JWTManager) encodeToken(claims *JWTClaims) (string, error) {
	header := map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": j.keyID,
	}

	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", fmt.Errorf("failed to marshal header: %w", err)
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("failed to marshal claims: %w", err)
	}

	headerEncoded := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsEncoded := base64.RawURLEncoding.EncodeToString(claimsJSON)

	signature, err := j.signToken(headerEncoded, claimsEncoded)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s.%s.%s", headerEncoded, claimsEncoded, base64.RawURLEncoding.EncodeToString(signature)), nil
}

func (j *JWTManager) decodeToken(tokenString string) (*JWTClaims, error) {
	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}

	headerJSON, err := base64URLDecode(parts[0])
	if err != nil {
		return nil, fmt.Errorf("failed to decode header: %w", err)
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, fmt.Errorf("failed to parse header: %w", err)
	}
	if header.Alg != "RS256" {
		return nil, fmt.Errorf("unsupported signing algorithm: %s", header.Alg)
	}

	sigBytes, err := base64URLDecode(parts[2])
	if err != nil {
		return nil, fmt.Errorf("failed to decode signature: %w", err)
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(j.publicKey, crypto.SHA256, hash[:], sigBytes); err != nil {
		return nil, errors.New("invalid token signature")
	}

	claimsJSON, err := base64URLDecode(parts[1])
	if err != nil {
		return nil, fmt.Errorf("failed to decode claims: %w", err)
	}
	var claims JWTClaims
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		return nil, fmt.Errorf("failed to parse claims: %w", err)
	}
	return &claims, nil
}

func (j *JWTManager) signToken(headerEncoded, claimsEncoded string) ([]byte, error) {
	message := headerEncoded + "." + claimsEncoded
	hash := sha256.Sum256([]byte(message))
	return rsa.SignPKCS1v15(rand.Reader, j.privateKey, crypto.SHA256, hash[:])
}

func splitAuthHeader(header string) []string {
	return strings.Fields(header)
}

func base64URLDecode(encoded string) ([]byte, error) {
	encoded = strings.TrimRight(encoded, "=")
	return base64.RawURLEncoding.DecodeString(encoded)
}
