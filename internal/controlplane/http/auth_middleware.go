// SPDX-License-Identifier: Apache-2.0

package http

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

type contextKey string

const (
	// UserContextKey stores the authenticated *models.User on the request context.
	UserContextKey contextKey = "user"
	// ClaimsContextKey stores the validated *auth.JWTClaims on the request context.
	ClaimsContextKey contextKey = "claims"
)

// JWTAuthMiddleware enforces unified JWT (RS256) and optional static API token authentication with RBAC.
type JWTAuthMiddleware struct {
	jwtManager  *auth.JWTManager
	userRepo    ports.UserRepository
	staticToken []byte
	logger      *slog.Logger
}

// NewJWTAuthMiddleware creates a new JWT authentication middleware.
func NewJWTAuthMiddleware(jwtManager *auth.JWTManager, userRepo ports.UserRepository, logger *slog.Logger) *JWTAuthMiddleware {
	return &JWTAuthMiddleware{
		jwtManager: jwtManager,
		userRepo:   userRepo,
		logger:     logger,
	}
}

// SetStaticToken allows a configured static API token (via Bearer or X-API-Key) to authenticate as admin.
func (m *JWTAuthMiddleware) SetStaticToken(token string) {
	if token == "" {
		m.staticToken = nil
		return
	}
	m.staticToken = []byte(token)
}

// Middleware returns the HTTP handler middleware.
func (m *JWTAuthMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip authentication for public endpoints
		if m.isPublicEndpoint(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		// Allow static API token (CLI / automation) via Bearer, token, or X-API-Key header
		if len(m.staticToken) > 0 {
			candidate := extractAnyToken(r)
			if len(candidate) > 0 && subtle.ConstantTimeCompare([]byte(candidate), m.staticToken) == 1 {
				now := time.Now().UTC()
				claims := &auth.JWTClaims{
					UserID:    "api-token",
					Role:      string(models.RoleAdmin),
					IssuedAt:  now,
					ExpiresAt: now.Add(time.Hour),
				}
				ctx := context.WithValue(r.Context(), ClaimsContextKey, claims)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}

		// Extract JWT token from Authorization: Bearer header
		token, err := auth.ExtractTokenFromRequest(r.Header.Get("Authorization"))
		if err != nil {
			m.logger.Warn("missing or invalid auth token", slog.String("path", r.URL.Path))
			m.sendError(w, "unauthorized: missing or invalid authentication token", http.StatusUnauthorized)
			return
		}

		// Validate token
		claims, err := m.jwtManager.ValidateToken(token)
		if err != nil {
			m.logger.Warn("invalid token", slog.Any("error", err), slog.String("path", r.URL.Path))
			m.sendError(w, "unauthorized: invalid or expired token", http.StatusUnauthorized)
			return
		}

		// Verify user exists and is enabled when userRepo is available
		var ctx context.Context = r.Context()
		if m.userRepo != nil {
			user, err := m.userRepo.GetUserByID(r.Context(), claims.UserID)
			if err != nil {
				m.logger.Warn("user not found", slog.String("user_id", claims.UserID), slog.String("path", r.URL.Path))
				m.sendError(w, "unauthorized: user not found", http.StatusUnauthorized)
				return
			}
			if !user.Enabled {
				m.logger.Warn("user account disabled", slog.String("user_id", claims.UserID), slog.String("path", r.URL.Path))
				m.sendError(w, "unauthorized: account disabled", http.StatusForbidden)
				return
			}
			ctx = context.WithValue(ctx, UserContextKey, user)
			m.logger.Info("authenticated request",
				slog.String("user_id", claims.UserID),
				slog.String("user_email", user.Email),
				slog.String("user_role", string(user.Role)),
				slog.String("path", r.URL.Path),
				slog.String("method", r.Method),
			)
		}

		ctx = context.WithValue(ctx, ClaimsContextKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func extractAnyToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}
	if strings.HasPrefix(authHeader, "token ") {
		return strings.TrimPrefix(authHeader, "token ")
	}
	return r.Header.Get("X-API-Key")
}

// RequireRole enforces role-based access control.
func (m *JWTAuthMiddleware) RequireRole(allowedRoles ...models.UserRole) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := r.Context().Value(ClaimsContextKey).(*auth.JWTClaims)
			if !ok {
				m.sendError(w, "unauthorized: missing claims", http.StatusUnauthorized)
				return
			}

			hasRole := false
			for _, role := range allowedRoles {
				if claims.Role == string(role) {
					hasRole = true
					break
				}
			}

			if !hasRole {
				m.sendError(w, "forbidden: insufficient permissions", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// isPublicEndpoint checks if the endpoint is public (no user JWT auth required).
func (m *JWTAuthMiddleware) isPublicEndpoint(path string) bool {
	exactPublicPaths := []string{
		"/healthz",
		"/readyz",
		"/api/v1/version",
		"/api/v1/status",
		"/api/v1/users/auth",
		"/api/v1/users/refresh",
		"/metrics",
	}

	for _, publicPath := range exactPublicPaths {
		if path == publicPath {
			return true
		}
	}

	return false
}

// sendError sends an error response.
func (m *JWTAuthMiddleware) sendError(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
