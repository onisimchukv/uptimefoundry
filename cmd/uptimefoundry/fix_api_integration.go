// SPDX-License-Identifier: Apache-2.0

// This file contains the API integration fixes to be applied to main.go

package main

import (
	"net/http"
	"strings"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/controlplane/http"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ============================================================================
// FIX 1: Add JWT Manager Initialization
// ============================================================================

// After database initialization (around line 276), add:
func initJWTManager(logger *slog.Logger) (*auth.JWTManager, error) {
	jwtManager, err := auth.NewJWTManager()
	if err != nil {
		logger.Error("failed to create JWT manager", slog.Any("error", err))
		return nil, err
	}
	logger.Info("initialized JWT manager")
	return jwtManager, nil
}

// ============================================================================
// FIX 2: Add Auth Middleware Initialization
// ============================================================================

// After repositories are initialized (around line 191), add:
func initAuthMiddleware(logger *slog.Logger) (*http.AuthMiddleware, error) {
	// jwtManager should be initialized before this
	jwtManager, err := initJWTManager(logger)
	if err != nil {
		return nil, err
	}

	authMiddleware := http.NewAuthMiddleware(jwtManager, userRepo, logger)
	logger.Info("initialized auth middleware")
	return authMiddleware, nil
}

// ============================================================================
// FIX 3: Apply Auth Middleware to Protected Endpoints
// ============================================================================

// Example: Wrap protected endpoints with auth middleware

// WrapIncidentsEndpoint wraps the incidents endpoint with auth middleware
func WrapIncidentsEndpoint(authMiddleware *http.AuthMiddleware, handler http.HandlerFunc) http.Handler {
	return authMiddleware.Middleware(handler)
}

// WrapInvestigationsEndpoint wraps the investigations endpoint with auth middleware
func WrapInvestigationsEndpoint(authMiddleware *http.AuthMiddleware, handler http.HandlerFunc) http.Handler {
	return authMiddleware.Middleware(handler)
}

// WrapRemediationsEndpoint wraps the remediations endpoint with auth middleware
func WrapRemediationsEndpoint(authMiddleware *http.AuthMiddleware, handler http.HandlerFunc) http.Handler {
	return authMiddleware.Middleware(handler)
}

// WrapAgentEndpoint wraps the agent endpoint with auth middleware
func WrapAgentEndpoint(authMiddleware *http.AuthMiddleware, handler http.HandlerFunc) http.Handler {
	return authMiddleware.Middleware(handler)
}

// WrapKnowledgeEndpoint wraps the knowledge endpoint with auth middleware
func WrapKnowledgeEndpoint(authMiddleware *http.AuthMiddleware, handler http.HandlerFunc) http.Handler {
	return authMiddleware.Middleware(handler)
}

// ============================================================================
// FIX 4: Add Rate Limiting Middleware
// ============================================================================

type RateLimiter struct {
	requests map[string][]time.Time
	mu       sync.RWMutex
	limit    int
	window   time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		requests: make(map[string][]time.Time),
		limit:    limit,
		window:   window,
	}
}

func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)

	// Clean up old requests
	var validRequests []time.Time
	for _, t := range rl.requests[key] {
		if t.After(windowStart) {
			validRequests = append(validRequests, t)
		}
	}

	// Check if under limit
	if len(validRequests) >= rl.limit {
		rl.requests[key] = validRequests
		return false
	}

	// Add current request
	rl.requests[key] = append(validRequests, now)
	return true
}

// ============================================================================
// FIX 5: Add Error Handling Middleware
// ============================================================================

type ErrorHandlingMiddleware struct {
	logger *slog.Logger
}

func NewErrorHandlingMiddleware(logger *slog.Logger) *ErrorHandlingMiddleware {
	return &ErrorHandlingMiddleware{logger: logger}
}

func (m *ErrorHandlingMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Set headers
		w.Header().Set("X-Request-ID", generateRequestID())
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")

		startTime := time.Now()

		next.ServeHTTP(w, r)

		// Log request
		duration := time.Since(startTime)
		statusCode := getColor(w)
		m.logger.Info("http request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", statusCode),
			slog.Duration("duration", duration),
		)
	})
}

func generateRequestID() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), rand.Intn(10000))
}

func getColor(w *http.ResponseWriter) int {
	if w == nil {
		return 0
	}
	if hdr, ok := w.(http.Header); ok {
		if status := hdr.Get("X-Status-Code"); status != "" {
			if code, err := strconv.Atoi(status); err == nil {
				return code
			}
		}
	}
	return http.StatusOK
}

// ============================================================================
// FIX 6: Update Public Endpoints List
// ============================================================================

// Add these to the isPublicEndpoint function in auth_middleware.go:
var publicEndpoints = []string{
	"/healthz",
	"/readyz",
	"/api/v1/version",
	"/api/v1/status",
	"/api/v1/users",
	"/api/v1/users/auth",
	"/api/v1/users/auth/*",
	"/metrics",
	"/logs",
	"/mcp/*", // MCP endpoints are public
}

// ============================================================================
// FIX 7: Add API Key Authentication (Optional)
// ============================================================================

type APIKeyAuth struct {
	keys map[string]string // key -> user_id
}

func NewAPIKeyAuth(keys map[string]string) *APIKeyAuth {
	return &APIKeyAuth{keys: keys}
}

func (a *APIKeyAuth) Validate(key string) (*models.User, error) {
	userID, ok := a.keys[key]
	if !ok {
		return nil, errors.New("invalid API key")
	}
	// In production, fetch user from database
	return &models.User{ID: userID}, nil
}

// ============================================================================
// FIX 8: Add Request Validation Middleware
// ============================================================================

type RequestValidation struct {
	logger *slog.Logger
}

func NewRequestValidation(logger *slog.Logger) *RequestValidation {
	return &RequestValidation{logger: logger}
}

func (v *RequestValidation) ValidateJSON(body []byte, maxBytes int64) error {
	if len(body) > maxBytes {
		return fmt.Errorf("request body too large: %d bytes (max %d)", len(body), maxBytes)
	}
	// Add JSON validation here
	return nil
}

// ============================================================================
// FIX 9: Add Logging Middleware
// ============================================================================

type LoggingMiddleware struct {
	logger *slog.Logger
}

func NewLoggingMiddleware(logger *slog.Logger) *LoggingMiddleware {
	return &LoggingMiddleware{logger: logger}
}

func (m *LoggingMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.logger.Info("incoming request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.String("remote_addr", r.RemoteAddr),
			slog.String("user_agent", r.UserAgent()),
		)
		next.ServeHTTP(w, r)
	})
}
