// SPDX-License-Identifier: Apache-2.0

package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

// AgentResponse represents an agent in API responses
type AgentResponse struct {
	AgentID         string                    `json:"agent_id"`
	EnvironmentID   string                    `json:"environment_id"`
	AgentType       models.AgentType          `json:"agent_type"`
	HostFingerprint string                    `json:"host_fingerprint"`
	Tier            models.AgentTier          `json:"tier"`
	HealthStatus    models.AgentStatus        `json:"health_status"`
	Capabilities    map[string]any            `json:"capabilities,omitempty"`
	StartedAt       time.Time                 `json:"started_at"`
	LastHeartbeatAt time.Time                 `json:"last_heartbeat_at"`
	LastSeen        time.Time                 `json:"last_seen"`
	CreatedAt       time.Time                 `json:"created_at"`
	UpdatedAt       time.Time                 `json:"updated_at"`
}

// AgentCreateRequest represents a request to create a new agent
type AgentCreateRequest struct {
	EnvironmentID   string                    `json:"environment_id"`
	AgentType       models.AgentType          `json:"agent_type"`
	HostFingerprint string                    `json:"host_fingerprint"`
	Tier            models.AgentTier          `json:"tier"`
	Capabilities    map[string]any            `json:"capabilities,omitempty"`
}

// AgentFilters filters for listing agents
type AgentFilters struct {
	EnvironmentID string
	AgentType     models.AgentType
	Status        models.AgentStatus
	Tier          models.AgentTier
	Limit         int
	Offset        int
}

// agentsHandler handles agent-related HTTP requests
type agentsHandler struct {
	agentRepo ports.AgentRepository
}

// NewAgentsHandler creates a new agents handler
func NewAgentsHandler(agentRepo ports.AgentRepository) http.Handler {
	handler := &agentsHandler{agentRepo: agentRepo}
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/agents", handler.handleAgents)
	mux.HandleFunc("/api/v1/agents/", handler.handleAgentByID)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
	})
}

func (h *agentsHandler) handleAgents(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listAgents(w, r)
	case http.MethodPost:
		h.createAgent(w, r)
	default:
		h.sendError(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *agentsHandler) handleAgentByID(w http.ResponseWriter, r *http.Request) {
	agentID := r.URL.Path[len("/api/v1/agents/"):]

	switch r.Method {
	case http.MethodGet:
		h.getAgent(w, r, agentID)
	case http.MethodPatch:
		h.updateAgent(w, r, agentID)
	case http.MethodDelete:
		h.deleteAgent(w, r, agentID)
	default:
		h.sendError(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *agentsHandler) listAgents(w http.ResponseWriter, r *http.Request) {
	envID := r.URL.Query().Get("environment_id")
	agentType := models.AgentType(r.URL.Query().Get("agent_type"))
	status := models.AgentStatus(r.URL.Query().Get("status"))
	tier := models.AgentTier(r.URL.Query().Get("tier"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	filters := &models.AgentFilters{
		EnvironmentID: envID,
		AgentType:     agentType,
		Status:        status,
		Tier:          tier,
		Limit:         limit,
		Offset:        offset,
	}

	agents, err := h.agentRepo.ListAgents(r.Context(), filters)
	if err != nil {
		h.sendError(w, "failed to list agents", http.StatusInternalServerError)
		return
	}

	var response []AgentResponse
	for _, agent := range agents {
		response = append(response, AgentResponse{
			AgentID:         agent.AgentID,
			EnvironmentID:   agent.EnvironmentID,
			AgentType:       agent.AgentType,
			HostFingerprint: agent.HostFingerprint,
			Tier:            agent.Tier,
			HealthStatus:    agent.HealthStatus,
			Capabilities:    agent.Capabilities,
			StartedAt:       agent.StartedAt,
			LastHeartbeatAt: agent.LastHeartbeatAt,
			LastSeen:        agent.LastSeen,
			CreatedAt:       agent.CreatedAt,
			UpdatedAt:       agent.UpdatedAt,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (h *agentsHandler) createAgent(w http.ResponseWriter, r *http.Request) {
	var req AgentCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.sendError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.EnvironmentID == "" || req.AgentType == "" || req.HostFingerprint == "" {
		h.sendError(w, "environment_id, agent_type, and host_fingerprint are required", http.StatusBadRequest)
		return
	}

	agent := &models.Agent{
		EnvironmentID:   req.EnvironmentID,
		AgentType:       req.AgentType,
		HostFingerprint: req.HostFingerprint,
		Tier:            req.Tier,
		Capabilities:    req.Capabilities,
		StartedAt:       time.Now(),
		LastHeartbeatAt: time.Now(),
		LastSeen:        time.Now(),
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}

	if err := h.agentRepo.CreateAgent(r.Context(), agent); err != nil {
		h.sendError(w, "failed to create agent", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(agent)
}

func (h *agentsHandler) getAgent(w http.ResponseWriter, r *http.Request, agentID string) {
	agent, err := h.agentRepo.GetAgent(r.Context(), agentID)
	if err != nil {
		h.sendError(w, "agent not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(AgentResponse{
		AgentID:         agent.AgentID,
		EnvironmentID:   agent.EnvironmentID,
		AgentType:       agent.AgentType,
		HostFingerprint: agent.HostFingerprint,
		Tier:            agent.Tier,
		HealthStatus:    agent.HealthStatus,
		Capabilities:    agent.Capabilities,
		StartedAt:       agent.StartedAt,
		LastHeartbeatAt: agent.LastHeartbeatAt,
		LastSeen:        agent.LastSeen,
		CreatedAt:       agent.CreatedAt,
		UpdatedAt:       agent.UpdatedAt,
	})
}

func (h *agentsHandler) updateAgent(w http.ResponseWriter, r *http.Request, agentID string) {
	var req struct {
		Tier            models.AgentTier          `json:"tier,omitempty"`
		HealthStatus    models.AgentStatus        `json:"health_status,omitempty"`
		Capabilities    map[string]any            `json:"capabilities,omitempty"`
		LastSeen        time.Time                 `json:"last_seen,omitempty"`
		LastHeartbeatAt time.Time                 `json:"last_heartbeat_at,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.sendError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	agent, err := h.agentRepo.GetAgent(r.Context(), agentID)
	if err != nil {
		h.sendError(w, "agent not found", http.StatusNotFound)
		return
	}

	if req.Tier != "" {
		agent.Tier = req.Tier
	}
	if req.HealthStatus != "" {
		agent.HealthStatus = req.HealthStatus
	}
	if req.Capabilities != nil {
		agent.Capabilities = req.Capabilities
	}
	if !req.LastSeen.IsZero() {
		agent.LastSeen = req.LastSeen
	}
	if !req.LastHeartbeatAt.IsZero() {
		agent.LastHeartbeatAt = req.LastHeartbeatAt
	}
	agent.UpdatedAt = time.Now()

	if err := h.agentRepo.UpdateAgent(r.Context(), agent); err != nil {
		h.sendError(w, "failed to update agent", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(agent)
}

func (h *agentsHandler) deleteAgent(w http.ResponseWriter, r *http.Request, agentID string) {
	if err := h.agentRepo.DeleteAgent(r.Context(), agentID); err != nil {
		h.sendError(w, "failed to delete agent", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "deleted", "agent_id": agentID})
}

func (h *agentsHandler) sendError(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
