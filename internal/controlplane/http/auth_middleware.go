// SPDX-License-Identifier: Apache-2.0

package http

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

// AuthMiddleware enforces JWT token authentication
type AuthMiddleware struct {
	jwtManager *auth.JWTManager
	userRepo   ports.UserRepository
	logger     *slog.Logger
}

// NewAuthMiddleware creates a new authentication middleware
func NewAuthMiddleware(jwtManager *auth.JWTManager, userRepo ports.UserRepository, logger *slog.Logger) *AuthMiddleware {
	return &AuthMiddleware{
		jwtManager: jwtManager,
		userRepo:   userRepo,
		logger:     logger,
	}
}

// Middleware returns the HTTP handler middleware
func (m *AuthMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip authentication for public endpoints
		if m.isPublicEndpoint(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		// Extract token from request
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

		// Verify user exists
		user, err := m.userRepo.GetUserByID(r.Context(), claims.UserID)
		if err != nil {
			m.logger.Warn("user not found", slog.String("user_id", claims.UserID), slog.String("path", r.URL.Path))
			m.sendError(w, "unauthorized: user not found", http.StatusUnauthorized)
			return
		}

		// Check if user is enabled
		if !user.Enabled {
			m.logger.Warn("user account disabled", slog.String("user_id", claims.UserID), slog.String("path", r.URL.Path))
			m.sendError(w, "unauthorized: account disabled", http.StatusForbidden)
			return
		}

		// Set user context
		ctx := context.WithValue(r.Context(), "user", user)
		ctx = context.WithValue(ctx, "claims", claims)

		// Log authenticated request
		m.logger.Info("authenticated request",
			slog.String("user_id", claims.UserID),
			slog.String("user_email", user.Email),
			slog.String("user_role", user.Role),
			slog.String("path", r.URL.Path),
			slog.String("method", r.Method),
		)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRole enforces role-based access control
func (m *AuthMiddleware) RequireRole(allowedRoles ...models.UserRole) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := r.Context().Value("claims").(*auth.JWTClaims)
			if !ok {
				m.sendError(w, "unauthorized: missing claims", http.StatusUnauthorized)
				return
			}

			// Check if user has required role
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

// isPublicEndpoint checks if the endpoint is public (no auth required)
func (m *AuthMiddleware) isPublicEndpoint(path string) bool {
	publicPaths := []string{
		"/healthz",
		"/readyz",
		"/api/v1/version",
		"/api/v1/status",
		"/api/v1/users",
		"/api/v1/users/auth",
		"/metrics",
		"/logs",
	}

	for _, publicPath := range publicPaths {
		if strings.HasPrefix(path, publicPath) {
			return true
		}
	}

	return false
}

// sendError sends an error response
func (m *AuthMiddleware) sendError(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
