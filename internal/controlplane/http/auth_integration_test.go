// SPDX-License-Identifier: Apache-2.0

package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// MockUserRepository implements ports.UserRepository for integration testing
type MockUserRepository struct {
	users map[string]*models.User
}

func (m *MockUserRepository) Create(email, password, role string) (*models.User, error) {
	id := "test-user-id-" + email
	user := &models.User{
		ID:              id,
		Email:           email,
		PasswordHash:    "hashed-password",
		Role:            models.UserRole(role),
		Enabled:         true,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	m.users[id] = user
	return user, nil
}

func (m *MockUserRepository) GetUserByID(id string) (*models.User, error) {
	user, ok := m.users[id]
	if !ok {
		return nil, postgres.ErrUserNotFound
	}
	return user, nil
}

func (m *MockUserRepository) GetUserByEmail(email string) (*models.User, error) {
	for _, user := range m.users {
		if user.Email == email {
			return user, nil
		}
	}
	return nil, postgres.ErrUserNotFound
}

func (m *MockUserRepository) Authenticate(email, password string) (*models.User, error) {
	user, _ := m.GetUserByEmail(email)
	if user != nil {
		return user, nil
	}
	return nil, postgres.ErrUserNotFound
}

func (m *MockUserRepository) UpdateAuthToken(userID string, token string) error {
	return nil
}

func (m *MockUserRepository) UpdateUserPassword(id, newPassword string) error {
	return nil
}

func (m *MockUserRepository) DeleteUser(id string) error {
	delete(m.users, id)
	return nil
}

func (m *MockUserRepository) Get() ([]*models.User, error) {
	users := make([]*models.User, 0, len(m.users))
	for _, user := range m.users {
		users = append(users, user)
	}
	return users, nil
}

func (m *MockUserRepository) GetAuthToken() (string, error) {
	return "test-auth-token", nil
}

// MockAuthHandler implements ports.AuthHandler for testing
type MockAuthHandler struct {
	repo ports.UserRepository
}

func (m *MockAuthHandler) Register(email, password, name, role string) (*auth.TokenResponse, error) {
	user := &models.User{
		ID:              "test-user-id",
		Email:           email,
		PasswordHash:    "hashed-password",
		Role:            models.UserRole(role),
		Enabled:         true,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}

	token, err := m.repo.Create(email, password, role)
	if err != nil {
		return nil, err
	}

	return &auth.TokenResponse{
		Token:     token,
		ExpiresAt: token.ExpiresAt,
		UserID:    token.UserID,
		Role:      token.Role,
	}, nil
}

func (m *MockAuthHandler) Login(email, password string) (*auth.TokenResponse, error) {
	user, err := m.repo.Authenticate(email, password)
	if err != nil {
		return nil, err
	}

	token, err := auth.GenerateTokenForUser(user)
	if err != nil {
		return nil, err
	}

	return &auth.TokenResponse{
		Token:     token.Token,
		ExpiresAt: token.ExpiresAt,
		UserID:    token.UserID,
		Role:      token.Role,
	}, nil
}

func (m *MockAuthHandler) Refresh(token string) (*auth.TokenResponse, error) {
	manager, _ := auth.NewJWTManager()
	refreshed, err := manager.RefreshToken(token)
	if err != nil {
		return nil, err
	}

	return &auth.TokenResponse{
		Token:     refreshed.Token,
		ExpiresAt: refreshed.ExpiresAt,
		UserID:    refreshed.UserID,
		Role:      refreshed.Role,
	}, nil
}

func TestAuthRegisterEndpoint(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	// Create auth handler
	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request
	body := map[string]string{
		"email":    "test@example.com",
		"password": "SecurePass123!",
		"name":     "Test User",
		"role":     "operator",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/register", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	// Create response recorder
	w := httptest.NewRecorder()

	// Call handler
	authHandler.Register(w, req)

	// Check response
	var response map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &response)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	if response["success"] != true {
		t.Error("Expected success to be true")
	}

	if response["data"] == nil {
		t.Error("Expected data to be present")
	}
}

func TestAuthLoginEndpoint(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	// Create auth handler
	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request
	body := map[string]string{
		"email":    "test@example.com",
		"password": "SecurePass123!",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/login", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	// Create response recorder
	w := httptest.NewRecorder()

	// Call handler
	authHandler.Login(w, req)

	// Check response
	var response map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &response)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	if response["success"] != true {
		t.Error("Expected success to be true")
	}

	if response["data"] == nil {
		t.Error("Expected data to be present")
	}
}

func TestAuthLoginInvalidPassword(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request with wrong password
	body := map[string]string{
		"email":    "test@example.com",
		"password": "WrongPassword123!",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/login", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	authHandler.Login(w, req)

	// Should return 401 Unauthorized
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", w.Code)
	}
}

func TestAuthLoginNonExistentUser(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request with non-existent user
	body := map[string]string{
		"email":    "nonexistent@example.com",
		"password": "SecurePass123!",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/login", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	authHandler.Login(w, req)

	// Should return 401 Unauthorized
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", w.Code)
	}
}

func TestAuthRefreshToken(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request
	body := map[string]string{
		"token": "valid-refresh-token-123",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/refresh", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	authHandler.RefreshToken(w, req)

	// Should return 200 OK
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	if w.Body.Len() == 0 {
		t.Error("Expected response body")
	}
}

func TestAuthInvalidRequest(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request with invalid data
	body := map[string]string{}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/login", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	authHandler.Login(w, req)

	// Should return 400 Bad Request
	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestAuthRegisterWithInvalidEmail(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request with invalid email
	body := map[string]string{
		"email":    "invalid-email",
		"password": "SecurePass123!",
		"name":     "Test User",
		"role":     "operator",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/register", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	authHandler.Register(w, req)

	// Should return 400 Bad Request
	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestAuthRegisterWithShortPassword(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test request with short password
	body := map[string]string{
		"email":    "test@example.com",
		"password": "short",
		"name":     "Test User",
		"role":     "operator",
	}

	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth/register", bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	authHandler.Register(w, req)

	// Should return 400 Bad Request
	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestAuthProtectedEndpointWithToken(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Protected resource accessed"))
	})

	// Wrap with auth middleware
	authenticatedHandler := authMiddleware.Middleware(handler)

	// Generate a valid token
	manager, _ := auth.NewJWTManager()
	token, _ := manager.GenerateToken("test-user-id", "operator", 15*time.Minute)

	// Create test request with authorization header
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	req.Header.Set("Authorization", "Bearer "+token.Token)

	// Create response recorder
	w := httptest.NewRecorder()

	// Call handler
	authenticatedHandler.ServeHTTP(w, req)

	// Should return 200 OK
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}
}

func TestAuthProtectedEndpointWithoutToken(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Protected resource accessed"))
	})

	// Wrap with auth middleware
	authenticatedHandler := authMiddleware.Middleware(handler)

	// Create test request without authorization header
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)

	// Create response recorder
	w := httptest.NewRecorder()

	// Call handler
	authenticatedHandler.ServeHTTP(w, req)

	// Should return 401 Unauthorized
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", w.Code)
	}
}

func TestAuthPublicEndpoint(t *testing.T) {
	mockRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}
	mockHandler := &MockAuthHandler{
		repo: mockRepo,
	}

	authHandler := NewAuthHandler(mockHandler, mockRepo)

	// Create test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Public resource accessed"))
	})

	// Wrap with auth middleware (but endpoint is public)
	authenticatedHandler := authMiddleware.Middleware(handler)

	// Create test request without authorization header
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	// Create response recorder
	w := httptest.NewRecorder()

	// Call handler
	authenticatedHandler.ServeHTTP(w, req)

	// Should return 200 OK for public endpoint
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200 for public endpoint, got %d", w.Code)
	}
}
