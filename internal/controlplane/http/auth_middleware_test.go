// SPDX-License-Identifier: Apache-2.0

package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// MockUserRepository implements ports.UserRepository for testing
type MockUserRepository struct {
	users map[string]*models.User
}

func (m *MockUserRepository) Create(email, password, role string) (*models.User, error) {
	id := "test-user-id"
	user := &models.User{
		ID:          id,
		Email:       email,
		PasswordHash: "hashed-password",
		Role:        models.UserRole(role),
		Enabled:     true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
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

func TestAuthMiddlewareUnauthorized(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	// Create test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with auth middleware
	protectedHandler := authMiddleware.Middleware(handler)

	// Create request without authorization header
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 401 Unauthorized
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", w.Code)
	}
}

func TestAuthMiddlewareValidToken(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	// Create a test user
	testUser := &models.User{
		ID:       "test-user-id",
		Email:    "test@example.com",
		PasswordHash: "hashed-password",
		Role:     models.RoleOperator,
		Enabled:  true,
	}
	mockUserRepo.users["test-user-id"] = testUser

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	// Create test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with auth middleware
	protectedHandler := authMiddleware.Middleware(handler)

	// Generate a valid token
	token, _ := jwtManager.GenerateToken("test-user-id", "operator", 15*time.Minute)

	// Create request with valid authorization header
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+token.Token)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 200 OK
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}
}

func TestAuthMiddlewareExpiredToken(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	protectedHandler := authMiddleware.Middleware(handler)

	// Generate an expired token
	token, _ := jwtManager.GenerateToken("test-user", "operator", -1*time.Hour)

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+token.Token)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 401 Unauthorized
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 for expired token, got %d", w.Code)
	}
}

func TestAuthMiddlewareInvalidToken(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	protectedHandler := authMiddleware.Middleware(handler)

	// Create request with invalid authorization header
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "InvalidToken")
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 401 Unauthorized
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 for invalid token, got %d", w.Code)
	}
}

func TestAuthMiddlewarePublicEndpoint(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	// Create test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with auth middleware
	protectedHandler := authMiddleware.Middleware(handler)

	// Create request to public endpoint without auth
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 200 OK for public endpoint
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200 for public endpoint, got %d", w.Code)
	}
}

func TestRequireRoleAdmin(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with role requirement
	protectedHandler := authMiddleware.RequireRole(models.RoleAdmin)(handler)

	// Generate admin token
	adminToken, _ := jwtManager.GenerateToken("admin-user", "admin", 15*time.Minute)

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken.Token)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 200 OK for admin
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200 for admin, got %d", w.Code)
	}
}

func TestRequireRoleOperator(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with role requirement
	protectedHandler := authMiddleware.RequireRole(models.RoleOperator)(handler)

	// Generate operator token
	operatorToken, _ := jwtManager.GenerateToken("operator-user", "operator", 15*time.Minute)

	req := httptest.NewRequest(http.MethodGet, "/operator", nil)
	req.Header.Set("Authorization", "Bearer "+operatorToken.Token)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 200 OK for operator
	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200 for operator, got %d", w.Code)
	}
}

func TestRequireRoleDeny(t *testing.T) {
	jwtManager, _ := auth.NewJWTManager()
	mockUserRepo := &MockUserRepository{
		users: make(map[string]*models.User),
	}

	authMiddleware := NewAuthMiddleware(jwtManager, mockUserRepo, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with role requirement (admin only)
	protectedHandler := authMiddleware.RequireRole(models.RoleAdmin)(handler)

	// Generate operator token (should be denied)
	operatorToken, _ := jwtManager.GenerateToken("operator-user", "operator", 15*time.Minute)

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer "+operatorToken.Token)
	w := httptest.NewRecorder()

	protectedHandler.ServeHTTP(w, req)

	// Should return 403 Forbidden
	if w.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 for role denied, got %d", w.Code)
	}
}

func TestExtractTokenFromRequest(t *testing.T) {
	// Test valid authorization header
	token, err := auth.ExtractTokenFromRequest("Bearer test-token-123")
	if err != nil {
		t.Errorf("Failed to extract token: %v", err)
	} else if token != "test-token-123" {
		t.Errorf("Expected 'test-token-123', got '%s'", token)
	}

	// Test missing authorization header
	_, err = auth.ExtractTokenFromRequest("")
	if err == nil {
		t.Error("Expected error for missing authorization header")
	}

	// Test invalid authorization header format
	_, err = auth.ExtractTokenFromRequest("InvalidHeader")
	if err == nil {
		t.Error("Expected error for invalid authorization header format")
	}
}
