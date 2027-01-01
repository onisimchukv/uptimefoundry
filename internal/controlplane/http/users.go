// SPDX-License-Identifier: Apache-2.0

package http

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

// UserResponse represents a user with their authentication token
type UserResponse struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	AuthToken   string    `json:"auth_token,omitempty"`
	TokenExpiry time.Time `json:"token_expiry,omitempty"`
}

// CreateUserRequest represents a request to create a new user
type CreateUserRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role,omitempty"`
}

// AuthenticateRequest represents a request to authenticate a user
type AuthenticateRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginResponse represents a successful login response
type LoginResponse struct {
	User         UserResponse `json:"user"`
	RefreshToken string       `json:"refresh_token,omitempty"`
	TokenExpiry  time.Time    `json:"token_expiry"`
}

// RefreshRequest represents a request to rotate a refresh token.
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// ErrorResponse represents an error response
type ErrorResponse struct {
	Error string `json:"error"`
}

// usersHandler handles user-related HTTP requests
type usersHandler struct {
	userRepo   ports.UserRepository
	jwtManager *auth.JWTManager
	// loginLimiter blunts brute-force attempts against the login endpoint.
	loginLimiter *ipRateLimiter
}

// NewUsersHandler creates a new users handler
func NewUsersHandler(userRepo ports.UserRepository) http.Handler {
	return NewUsersHandlerWithJWT(userRepo, nil)
}

// NewUsersHandlerWithJWT creates a users handler that issues RS256 JWTs and rotating refresh tokens.
func NewUsersHandlerWithJWT(userRepo ports.UserRepository, jwtManager *auth.JWTManager) http.Handler {
	handler := &usersHandler{
		userRepo:   userRepo,
		jwtManager: jwtManager,
		// Allow a short burst of login attempts, then ~1 attempt per 5 seconds
		// sustained per client IP.
		loginLimiter: newIPRateLimiter(0.2, 5),
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/users", handler.handleUsers)
	mux.Handle("/api/v1/users/auth", handler.loginLimiter.Middleware(http.HandlerFunc(handler.handleAuth)))
	mux.HandleFunc("/api/v1/users/refresh", handler.handleRefresh)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
	})
}

func (h *usersHandler) handleUsers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.createUser(w, r)
	case http.MethodGet:
		h.getUsers(w, r)
	default:
		h.sendError(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *usersHandler) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.sendError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h.authenticate(w, r)
}

func (h *usersHandler) createUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.sendError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.Email == "" || req.Password == "" {
		h.sendError(w, "email and password are required", http.StatusBadRequest)
		return
	}

	user, err := h.userRepo.Create(r.Context(), req.Email, req.Password, req.Role)
	if err != nil {
		h.sendError(w, "failed to create user", http.StatusInternalServerError)
		return
	}

	response := UserResponse{
		ID:        user.ID,
		Email:     user.Email,
		Role:      string(user.Role),
		CreatedAt: user.CreatedAt,
		UpdatedAt: user.UpdatedAt,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(response) //nolint:gosec // G117: auth tokens are intentionally returned to the authenticated caller
}

func (h *usersHandler) getUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.userRepo.Get(r.Context())
	if err != nil {
		h.sendError(w, "failed to get users", http.StatusInternalServerError)
		return
	}

	var response []UserResponse
	for _, user := range users {
		response = append(response, UserResponse{
			ID:        user.ID,
			Email:     user.Email,
			Role:      string(user.Role),
			CreatedAt: user.CreatedAt,
			UpdatedAt: user.UpdatedAt,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response) //nolint:gosec // G117: auth tokens are intentionally returned to the authenticated caller
}

func (h *usersHandler) authenticate(w http.ResponseWriter, r *http.Request) {
	var req AuthenticateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.sendError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.Email == "" || req.Password == "" {
		h.sendError(w, "email and password are required", http.StatusBadRequest)
		return
	}

	user, err := h.userRepo.Authenticate(r.Context(), req.Email, req.Password)
	if err != nil {
		h.sendError(w, "invalid credentials", http.StatusUnauthorized)
		return
	}

	// Issue real RS256 JWT + rotating refresh token when JWTManager is wired
	if h.jwtManager != nil {
		pair, err := h.jwtManager.GenerateTokenContext(r.Context(), user.ID, string(user.Role), h.jwtManager.AccessTTL())
		if err != nil {
			h.sendError(w, "failed to generate jwt token", http.StatusInternalServerError)
			return
		}
		response := LoginResponse{
			User: UserResponse{
				ID:          user.ID,
				Email:       user.Email,
				Role:        string(user.Role),
				CreatedAt:   user.CreatedAt,
				UpdatedAt:   user.UpdatedAt,
				AuthToken:   pair.Token,
				TokenExpiry: pair.ExpiresAt,
			},
			RefreshToken: pair.RefreshToken,
			TokenExpiry:  pair.ExpiresAt,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(response) //nolint:gosec // G117: refresh tokens are intentionally returned to the authenticated caller
		return
	}

	// Fallback opaque token when JWTManager is not configured
	token, err := generateAuthToken()
	if err != nil {
		h.sendError(w, "failed to generate token", http.StatusInternalServerError)
		return
	}

	// Update user with token
	if err := h.userRepo.UpdateAuthToken(r.Context(), user.ID, token); err != nil {
		h.sendError(w, "failed to update auth token", http.StatusInternalServerError)
		return
	}

	expiresAt := time.Now().Add(24 * time.Hour)
	response := LoginResponse{
		User: UserResponse{
			ID:        user.ID,
			Email:     user.Email,
			Role:      string(user.Role),
			CreatedAt: user.CreatedAt,
			UpdatedAt: user.UpdatedAt,
			AuthToken: token,
		},
		TokenExpiry: expiresAt,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response) //nolint:gosec // G117: refresh tokens are intentionally returned to the authenticated caller
}

func (h *usersHandler) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.sendError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.jwtManager == nil {
		h.sendError(w, "jwt refresh unavailable", http.StatusServiceUnavailable)
		return
	}
	var req RefreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RefreshToken == "" {
		h.sendError(w, "refresh_token is required", http.StatusBadRequest)
		return
	}
	pair, err := h.jwtManager.RefreshTokenContext(r.Context(), req.RefreshToken)
	if err != nil {
		h.sendError(w, "invalid or expired refresh token", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"auth_token":    pair.Token,
		"refresh_token": pair.RefreshToken,
		"token_expiry":  pair.ExpiresAt,
		"user_id":       pair.UserID,
		"role":          pair.Role,
	})
}

func (h *usersHandler) sendError(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: message})
}

// generateAuthToken generates a cryptographically random 256-bit hex token.
func generateAuthToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
