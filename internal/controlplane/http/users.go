// SPDX-License-Identifier: Apache-2.0

package http

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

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
	User      UserResponse `json:"user"`
	TokenExpiry time.Time `json:"token_expiry"`
}

// ErrorResponse represents an error response
type ErrorResponse struct {
	Error string `json:"error"`
}

// usersHandler handles user-related HTTP requests
type usersHandler struct {
	userRepo ports.UserRepository
}

// NewUsersHandler creates a new users handler
func NewUsersHandler(userRepo ports.UserRepository) http.Handler {
	handler := &usersHandler{userRepo: userRepo}
	mux := http.NewServeMux()
	
	mux.HandleFunc("/api/v1/users", handler.handleUsers)
	mux.HandleFunc("/api/v1/users/auth", handler.handleAuth)
	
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
	switch r.Method {
	case http.MethodPost:
		h.authenticate(w, r)
	case http.MethodGet:
		h.getAuthToken(w, r)
	default:
		h.sendError(w, "method not allowed", http.StatusMethodNotAllowed)
	}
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
	json.NewEncoder(w).Encode(response)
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
	json.NewEncoder(w).Encode(response)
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

	// Generate a new auth token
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
	json.NewEncoder(w).Encode(response)
}

func (h *usersHandler) getAuthToken(w http.ResponseWriter, r *http.Request) {
	// Get auth token for the current user
	token, err := h.userRepo.GetAuthToken(r.Context())
	if err != nil {
		h.sendError(w, "failed to get auth token", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"auth_token": token})
}

func (h *usersHandler) sendError(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(ErrorResponse{Error: message})
}

// generateAuthToken generates a cryptographically random 256-bit hex token.
func generateAuthToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
