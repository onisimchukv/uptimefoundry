// SPDX-License-Identifier: Apache-2.0

package topology

import (
	"context"
	"fmt"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// TopologyService handles agent topology operations
type TopologyService struct {
	agentRepo     *postgres.AgentRepository
	relRepo       *postgres.RelationshipRepository
}

// NewTopologyService creates a new topology service
func NewTopologyService(agentRepo *postgres.AgentRepository, relRepo *postgres.RelationshipRepository) *TopologyService {
	return &TopologyService{
		agentRepo:  agentRepo,
		relRepo:    relRepo,
	}
}

// GetAgentTopology retrieves the complete topology for an agent
func (s *TopologyService) GetAgentTopology(ctx context.Context, agentID string) (*models.AgentTopology, error) {
	return s.agentRepo.GetAgentTopology(ctx, agentID)
}

// ListAgents retrieves a paginated list of agents
func (s *TopologyService) ListAgents(ctx context.Context, filters *models.AgentFilters) ([]*models.Agent, error) {
	return s.agentRepo.ListAgents(ctx, filters)
}

// GetAgent retrieves an agent by ID
func (s *TopologyService) GetAgent(ctx context.Context, agentID string) (*models.Agent, error) {
	return s.agentRepo.GetAgent(ctx, agentID)
}

// CreateAgent creates a new agent
func (s *TopologyService) CreateAgent(ctx context.Context, agent *models.Agent) error {
	return s.agentRepo.CreateAgent(ctx, agent)
}

// UpdateAgent updates an existing agent
func (s *TopologyService) UpdateAgent(ctx context.Context, agent *models.Agent) error {
	return s.agentRepo.UpdateAgent(ctx, agent)
}

// DeleteAgent deletes an agent
func (s *TopologyService) DeleteAgent(ctx context.Context, agentID string) error {
	return s.agentRepo.DeleteAgent(ctx, agentID)
}

// CalculateBlastRadius calculates the blast radius of an agent failure
func (s *TopologyService) CalculateBlastRadius(ctx context.Context, agentID string) (*models.BlastRadiusResult, error) {
	return s.agentRepo.CalculateBlastRadius(ctx, agentID)
}

// ProcessRelationship processes an agent relationship from heartbeat
func (s *TopologyService) ProcessRelationship(ctx context.Context, envID, sourceID, targetID string, relType models.AgentRelationshipType, attrs map[string]any) error {
	rel := &models.AgentRelationship{
		EnvironmentID: envID,
		SourceAgentID: sourceID,
		TargetAgentID: targetID,
		Type:          relType,
		Attributes:    attrs,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	return s.relRepo.CreateRelationship(ctx, rel)
}

// DeleteRelationship deletes a relationship
func (s *TopologyService) DeleteRelationship(ctx context.Context, id string) error {
	return s.relRepo.DeleteRelationship(ctx, id)
}

// GetNeighbors gets all neighbors of an agent
func (s *TopologyService) GetNeighbors(ctx context.Context, agentID string) (map[string]*models.NeighborInfo, error) {
	return s.relRepo.GetNeighbors(ctx, agentID)
}

// GetDependencies gets all dependencies of an agent
func (s *TopologyService) GetDependencies(ctx context.Context, agentID string) (map[string]*models.DependencyInfo, error) {
	return s.relRepo.GetDependencies(ctx, agentID)
}

// GetRelationships gets all relationships involving an agent
func (s *TopologyService) GetRelationships(ctx context.Context, agentID string) ([]*models.AgentRelationship, error) {
	// Get relationships where this agent is the source
	sourceReqs, err := s.relRepo.GetRelationshipsByAgent(ctx, agentID, true)
	if err != nil {
		return nil, err
	}
	
	// Get relationships where this agent is the target
	targetReqs, err := s.relRepo.GetRelationshipsByAgent(ctx, agentID, false)
	if err != nil {
		return nil, err
	}
	
	// Combine both
	allReqs := make([]*models.AgentRelationship, 0, len(sourceReqs)+len(targetReqs))
	allReqs = append(allReqs, sourceReqs...)
	allReqs = append(allReqs, targetReqs...)
	
	return allReqs, nil
}

// GetRelationship gets a specific relationship
func (s *TopologyService) GetRelationship(ctx context.Context, id string) (*models.AgentRelationship, error) {
	return s.relRepo.GetRelationship(ctx, id)
}

// ListRelationshipsByType gets all relationships of a specific type
func (s *TopologyService) ListRelationshipsByType(ctx context.Context, relType models.AgentRelationshipType) ([]*models.AgentRelationship, error) {
	return s.relRepo.ListRelationshipsByType(ctx, string(relType))
}

// UpdateAgentHealth updates the health status of an agent
func (s *TopologyService) UpdateAgentHealth(ctx context.Context, agentID, status string) error {
	agent, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return err
	}

	agent.HealthStatus = models.AgentStatus(status)
	agent.UpdatedAt = time.Now()

	return s.UpdateAgent(ctx, agent)
}

// UpdateAgentLastSeen updates the last seen timestamp of an agent
func (s *TopologyService) UpdateAgentLastSeen(ctx context.Context, agentID string) error {
	agent, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return err
	}

	agent.LastSeen = time.Now()
	agent.LastHeartbeatAt = time.Now()
	agent.UpdatedAt = time.Now()

	return s.UpdateAgent(ctx, agent)
}

// UpdateAgentCapabilities updates the capabilities of an agent
func (s *TopologyService) UpdateAgentCapabilities(ctx context.Context, agentID string, caps map[string]any) error {
	agent, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return err
	}

	agent.Capabilities = caps
	agent.UpdatedAt = time.Now()

	return s.UpdateAgent(ctx, agent)
}

// GetAgentCount returns the total count of agents
func (s *TopologyService) GetAgentCount(ctx context.Context) (int64, error) {
	return s.agentRepo.GetAgentCount(ctx)
}

// GetTopology retrieves topology data for a cluster with optional format and depth parameters
func (s *TopologyService) GetTopology(ctx context.Context, clusterID string, format string, depth int) (*TopologyResponse, error) {
	// Get all agents in the cluster
	agents, err := s.agentRepo.ListAgentsByCluster(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to list agents: %w", err)
	}

	// Get all relationships in the cluster
	relationships, err := s.relRepo.ListRelationshipsByCluster(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to list relationships: %w", err)
	}

	// Build nodes and edges from agents and relationships
	nodes := make([]*models.Agent, 0, len(agents))
	for _, agent := range agents {
		nodes = append(nodes, agent)
	}

	edges := make([]*models.AgentRelationship, 0, len(relationships))
	for _, rel := range relationships {
		edges = append(edges, rel)
	}

	// Create response
	response := &TopologyResponse{
		Nodes:    nodes,
		Edges:    edges,
		Metadata: metadata{
			ClusterID: clusterID,
		},
	}

	return response, nil
}

// TopologyResponse is the response structure for topology data
type TopologyResponse struct {
	Nodes    []*models.Agent
	Edges    []*models.AgentRelationship
	Metadata metadata
}

// metadata contains topology metadata
type metadata struct {
	ClusterID     string
	LastUpdated   time.Time
	Version       string
}
