// SPDX-License-Identifier: Apache-2.0

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
)

type mockUserRepo struct {
	users map[string]*models.User
}

func (m *mockUserRepo) Create(_ context.Context, email, password, role string) (*models.User, error) {
	u := &models.User{
		ID:        "user-" + email,
		Email:     email,
		Role:      models.UserRole(role),
		Enabled:   true,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	m.users[u.ID] = u
	return u, nil
}

func (m *mockUserRepo) Get(_ context.Context) ([]*models.User, error) {
	out := make([]*models.User, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	return out, nil
}

func (m *mockUserRepo) GetUserByID(_ context.Context, id string) (*models.User, error) {
	if u, ok := m.users[id]; ok {
		return u, nil
	}
	return nil, errors.New("user not found")
}

func (m *mockUserRepo) GetUserByEmail(_ context.Context, email string) (*models.User, error) {
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return nil, errors.New("user not found")
}

func (m *mockUserRepo) Authenticate(ctx context.Context, email, password string) (*models.User, error) {
	u, err := m.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if password != "secret" {
		return nil, errors.New("invalid credentials")
	}
	return u, nil
}

func (m *mockUserRepo) UpdateAuthToken(_ context.Context, userID, token string) error { return nil }
func (m *mockUserRepo) UpdateUserPassword(_ context.Context, id, newPassword string) error {
	return nil
}
func (m *mockUserRepo) DeleteUser(_ context.Context, id string) error {
	delete(m.users, id)
	return nil
}
func (m *mockUserRepo) GetAuthToken(_ context.Context) (string, error) { return "tok", nil }

type mockAgentRepo struct {
	agents map[string]*models.Agent
}

func (m *mockAgentRepo) GetAgent(_ context.Context, agentID string) (*models.Agent, error) {
	if a, ok := m.agents[agentID]; ok {
		return a, nil
	}
	return nil, errors.New("agent not found")
}
func (m *mockAgentRepo) ListAgents(_ context.Context, _ *models.AgentFilters) ([]*models.Agent, error) {
	out := make([]*models.Agent, 0, len(m.agents))
	for _, a := range m.agents {
		out = append(out, a)
	}
	return out, nil
}
func (m *mockAgentRepo) GetAgentCount(_ context.Context) (int64, error) {
	return int64(len(m.agents)), nil
}
func (m *mockAgentRepo) CreateAgent(_ context.Context, agent *models.Agent) error {
	if agent.AgentID == "" {
		agent.AgentID = "agent-1"
	}
	m.agents[agent.AgentID] = agent
	return nil
}
func (m *mockAgentRepo) UpdateAgent(_ context.Context, agent *models.Agent) error {
	m.agents[agent.AgentID] = agent
	return nil
}
func (m *mockAgentRepo) DeleteAgent(_ context.Context, agentID string) error {
	delete(m.agents, agentID)
	return nil
}
func (m *mockAgentRepo) GetAgentTopology(_ context.Context, _ string) (*models.AgentTopology, error) {
	return &models.AgentTopology{}, nil
}
func (m *mockAgentRepo) ListAgentsByCluster(_ context.Context, _ string) ([]*models.Agent, error) {
	return nil, nil
}
func (m *mockAgentRepo) CalculateBlastRadius(_ context.Context, _ string) (*models.BlastRadiusResult, error) {
	return &models.BlastRadiusResult{}, nil
}

func TestJWTAuthMiddlewareAndRBAC(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	jwtMgr, err := auth.NewJWTManager()
	if err != nil {
		t.Fatalf("new jwt manager: %v", err)
	}
	repo := &mockUserRepo{users: map[string]*models.User{
		"u-op":       {ID: "u-op", Email: "op@example.com", Role: models.RoleOperator, Enabled: true},
		"u-disabled": {ID: "u-disabled", Email: "off@example.com", Role: models.RoleAdmin, Enabled: false},
	}}
	mw := NewJWTAuthMiddleware(jwtMgr, repo, logger)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	protected := mw.Middleware(okHandler)
	adminOnly := mw.Middleware(mw.RequireRole(models.RoleAdmin)(okHandler))

	// Public endpoint succeeds without token
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /healthz, got %d", rec.Code)
	}

	// /api/v1/users is NOT public
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/users", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for /api/v1/users without token, got %d", rec.Code)
	}

	// /api/v1/users/auth IS public
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/users/auth", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/v1/users/auth, got %d", rec.Code)
	}

	// Valid operator token passes auth but fails admin role check
	opTok, err := jwtMgr.GenerateToken("u-op", string(models.RoleOperator), 15*time.Minute)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin", nil)
	req.Header.Set("Authorization", "Bearer "+opTok.Token)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid operator token, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin", nil)
	req.Header.Set("Authorization", "Bearer "+opTok.Token)
	rec = httptest.NewRecorder()
	adminOnly.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator on admin route, got %d", rec.Code)
	}

	// Disabled user returns 403
	disTok, err := jwtMgr.GenerateToken("u-disabled", string(models.RoleAdmin), 15*time.Minute)
	if err != nil {
		t.Fatalf("generate disabled token: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin", nil)
	req.Header.Set("Authorization", "Bearer "+disTok.Token)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled user, got %d", rec.Code)
	}

	// Static API token authenticates as admin alongside JWT
	mw.SetStaticToken("cli-static-secret")
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin", nil)
	req.Header.Set("X-API-Key", "cli-static-secret")
	rec = httptest.NewRecorder()
	adminOnly.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for static API token on admin route, got %d", rec.Code)
	}

	// /api/v1/users/refresh IS public
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/users/refresh", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/v1/users/refresh, got %d", rec.Code)
	}
}

func TestUsersAndAgentsHandlers(t *testing.T) {
	uRepo := &mockUserRepo{users: make(map[string]*models.User)}
	uHandler := NewUsersHandler(uRepo)

	body, _ := json.Marshal(CreateUserRequest{Email: "alice@example.com", Password: "secret", Role: "operator"}) //nolint:gosec // G117: test fixture exercising the auth DTO
	rec := httptest.NewRecorder()
	uHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating user, got %d: %s", rec.Code, rec.Body.String())
	}

	loginBody, _ := json.Marshal(AuthenticateRequest{Email: "alice@example.com", Password: "secret"}) //nolint:gosec // G117: test fixture exercising the auth DTO
	rec = httptest.NewRecorder()
	uHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/users/auth", bytes.NewReader(loginBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d: %s", rec.Code, rec.Body.String())
	}
	var loginResp LoginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if len(loginResp.User.AuthToken) != 64 {
		t.Fatalf("expected 64-char random hex token, got %q", loginResp.User.AuthToken)
	}

	// GET /api/v1/users/auth must be rejected (never leak stored tokens without login)
	rec = httptest.NewRecorder()
	uHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/users/auth", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /api/v1/users/auth, got %d", rec.Code)
	}

	aRepo := &mockAgentRepo{agents: make(map[string]*models.Agent)}
	aHandler := NewAgentsHandler(aRepo)
	aBody, _ := json.Marshal(AgentCreateRequest{
		EnvironmentID:   "env-1",
		AgentType:       models.AgentTypeHost,
		HostFingerprint: "fp-123",
		Tier:            1,
	})
	rec = httptest.NewRecorder()
	aHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/agents", bytes.NewReader(aBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating agent, got %d: %s", rec.Code, rec.Body.String())
	}
}
