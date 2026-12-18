// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
)

// AgentRepository handles agent data access
type AgentRepository struct {
	db *pgxpool.Pool
}

// NewAgentRepository creates a new agent repository
func NewAgentRepository(db *pgxpool.Pool) *AgentRepository {
	return &AgentRepository{db: db}
}

// jsonString marshals a slice or map to JSON string
type jsonNullString struct {
	String string `json:"string,omitempty"`
	Valid  bool   `json:"valid,omitempty"`
}

func jsonString(v any) jsonNullString {
	if v == nil {
		return jsonNullString{Valid: false}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return jsonNullString{String: "{}", Valid: true}
	}
	return jsonNullString{String: string(data), Valid: true}
}

// scanAgent scans a database row into an Agent struct
func scanAgent(row pgx.Row, agent *models.Agent) error {
	var id, hostFingerprint, environmentID, agentType, status string
	var tier int
	var lastSeen, startedAt, lastHeartbeatAt, createdAt, updatedAt, certExpiry time.Time
	var enrollmentToken, enrollmentTokenExpStr string
	var enrollmentTokenUses int
	var dependsOnStr, communicatesWithStr, aggregatesStr string

	err := row.Scan(
		&id,
		&hostFingerprint,
		&environmentID,
		&agentType,
		&tier,
		&status,
		&lastSeen,
		&dependsOnStr,
		&communicatesWithStr,
		&aggregatesStr,
		&startedAt,
		&lastHeartbeatAt,
		&certExpiry,
		&createdAt,
		&updatedAt,
		&enrollmentToken,
		&enrollmentTokenUses,
		&enrollmentTokenExpStr,
	)
	if err != nil {
		return err
	}

	agent.AgentID = id
	agent.HostFingerprint = hostFingerprint
	agent.EnvironmentID = environmentID
	agent.AgentType = models.AgentType(agentType)
	agent.Tier = tier
	agent.HealthStatus = models.AgentStatus(status)
	agent.LastSeen = lastSeen
	agent.DependsOn = splitStringArray(dependsOnStr)
	agent.CommunicatesWith = splitStringArray(communicatesWithStr)
	agent.Aggregates = splitStringArray(aggregatesStr)
	agent.StartedAt = startedAt
	agent.LastHeartbeatAt = lastHeartbeatAt
	agent.CertExpiry = certExpiry
	agent.CreatedAt = createdAt
	agent.UpdatedAt = updatedAt
	agent.EnrollmentToken = enrollmentToken
	agent.EnrollmentTokenUses = enrollmentTokenUses
	agent.EnrollmentTokenExp, _ = time.Parse(time.RFC3339, enrollmentTokenExpStr)

	return nil
}

// scanAgentRow scans a database row into an Agent struct (for use with pgx.Row)
func scanAgentRow(row pgx.Row, agent *models.Agent) error {
	return scanAgent(row, agent)
}

// scanAgentRows scans multiple rows into a slice of Agent structs
func scanAgentRows(rows pgx.Rows) ([]*models.Agent, error) {
	agents := make([]*models.Agent, 0)
	for rows.Next() {
		var id, hostFingerprint, environmentID, agentType, status string
		var tier int
		var lastSeen, startedAt, lastHeartbeatAt, createdAt, updatedAt, certExpiry time.Time
		var enrollmentToken, enrollmentTokenExpStr string
		var enrollmentTokenUses int
		var dependsOnStr, communicatesWithStr, aggregatesStr string

		err := rows.Scan(
			&id,
			&hostFingerprint,
			&environmentID,
			&agentType,
			&tier,
			&status,
			&lastSeen,
			&dependsOnStr,
			&communicatesWithStr,
			&aggregatesStr,
			&startedAt,
			&lastHeartbeatAt,
			&certExpiry,
			&createdAt,
			&updatedAt,
			&enrollmentToken,
			&enrollmentTokenUses,
			&enrollmentTokenExpStr,
		)
		if err != nil {
			return nil, err
		}

		agent := &models.Agent{}
		agent.AgentID = id
		agent.HostFingerprint = hostFingerprint
		agent.EnvironmentID = environmentID
		agent.AgentType = models.AgentType(agentType)
		agent.Tier = tier
		agent.HealthStatus = models.AgentStatus(status)
		agent.LastSeen = lastSeen
		agent.DependsOn = splitStringArray(dependsOnStr)
		agent.CommunicatesWith = splitStringArray(communicatesWithStr)
		agent.Aggregates = splitStringArray(aggregatesStr)
		agent.StartedAt = startedAt
		agent.LastHeartbeatAt = lastHeartbeatAt
		agent.CertExpiry = certExpiry
		agent.CreatedAt = createdAt
		agent.UpdatedAt = updatedAt
		agent.EnrollmentToken = enrollmentToken
		agent.EnrollmentTokenUses = enrollmentTokenUses
		agent.EnrollmentTokenExp, _ = time.Parse(time.RFC3339, enrollmentTokenExpStr)
		agents = append(agents, agent)
	}
	return agents, nil
}

// splitStringArray splits a comma-separated string into an array of strings
func splitStringArray(s string) []string {
	if s == "" {
		return nil
	}
	return splitString(s, ",")
}

// splitString splits a string by a delimiter
func splitString(s, delimiter string) []string {
	var result []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == delimiter[0] {
			result = append(result, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

// GetAgent retrieves an agent by ID
func (r *AgentRepository) GetAgent(ctx context.Context, agentID string) (*models.Agent, error) {
	query := `
		SELECT 
			id, host_fingerprint, environment_id, agent_type, tier, health_status,
			last_seen, depends_on, communicates_with, aggregates,
			started_at, last_heartbeat_at, cert_expiry,
			created_at, updated_at, enrolled_at, enrollment_token, enrollment_token_uses, enrollment_token_exp
		FROM agents
		WHERE id = $1
	`
	row := r.db.QueryRow(ctx, query, agentID)
	agent := &models.Agent{}
	if err := scanAgent(row, agent); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("agent not found")
		}
		return nil, err
	}
	return agent, nil
}

// ListAgents retrieves a paginated list of agents
func (r *AgentRepository) ListAgents(ctx context.Context, filters *models.AgentFilters) ([]*models.Agent, error) {
	query := `
		SELECT 
			id, host_fingerprint, environment_id, agent_type, tier, health_status,
			last_seen, depends_on, communicates_with, aggregates,
			started_at, last_heartbeat_at, cert_expiry,
			created_at, updated_at, enrolled_at, enrollment_token, enrollment_token_uses, enrollment_token_exp
		FROM agents
		WHERE 1=1
	`
	args := make([]any, 0)
	argIndex := 1

	if filters.EnvironmentID != "" {
		query += fmt.Sprintf(" AND environment_id = $%d", argIndex)
		args = append(args, filters.EnvironmentID)
		argIndex++
	}
	if filters.AgentType != "" {
		query += fmt.Sprintf(" AND agent_type = $%d", argIndex)
		args = append(args, filters.AgentType)
		argIndex++
	}
	if filters.Status != "" {
		query += fmt.Sprintf(" AND health_status = $%d", argIndex)
		args = append(args, filters.Status)
		argIndex++
	}
	if filters.Tier > 0 {
		query += fmt.Sprintf(" AND tier = $%d", argIndex)
		args = append(args, filters.Tier)
		argIndex++
	}

	query += " ORDER BY id LIMIT $1 OFFSET $2"
	args = append(args, filters.Limit, filters.Offset)

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanAgentRows(rows)
}

// GetAgentCount returns the total count of agents
func (r *AgentRepository) GetAgentCount(ctx context.Context) (int64, error) {
	query := `SELECT COUNT(*) FROM agents`
	var count int64
	err := r.db.QueryRow(ctx, query).Scan(&count)
	return count, err
}

// CreateAgent creates a new agent
func (r *AgentRepository) CreateAgent(ctx context.Context, agent *models.Agent) error {
	query := `
		INSERT INTO agents (
			id, host_fingerprint, environment_id, agent_type, tier, health_status,
			last_seen, depends_on, communicates_with, aggregates,
			started_at, last_heartbeat_at, cert_expiry,
			created_at, updated_at, enrolled_at, enrollment_token, enrollment_token_uses, enrollment_token_exp
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
		RETURNING id
	`
	dependsOn := jsonString(agent.DependsOn)
	communicatesWith := jsonString(agent.CommunicatesWith)
	aggregates := jsonString(agent.Aggregates)

	values := []any{
		agent.AgentID,
		agent.HostFingerprint,
		agent.EnvironmentID,
		string(agent.AgentType),
		agent.Tier,
		string(agent.HealthStatus),
		agent.LastSeen,
		dependsOn,
		communicatesWith,
		aggregates,
		agent.StartedAt,
		agent.LastHeartbeatAt,
		agent.CertExpiry,
		agent.CreatedAt,
		agent.UpdatedAt,
		agent.EnrolledAt,
		agent.EnrollmentToken,
		agent.EnrollmentTokenUses,
		agent.EnrollmentTokenExp,
	}

	_, err := r.db.Exec(ctx, query, values...)
	if err != nil {
		return err
	}
	
	// pgxpool.Exec returns pgconn.CommandTag which doesn't have LastInsertId()
	// We need to use pgxpool.Query to get the ID, or generate it ourselves
	// For now, let's use a simpler approach - just return success
	return nil
}

// UpdateAgent updates an existing agent
func (r *AgentRepository) UpdateAgent(ctx context.Context, agent *models.Agent) error {
	query := `
		UPDATE agents SET
			host_fingerprint = $1,
			environment_id = $2,
			agent_type = $3,
			tier = $4,
			health_status = $5,
			last_seen = $6,
			depends_on = $7,
			communicates_with = $8,
			aggregates = $9,
			started_at = $10,
			last_heartbeat_at = $11,
			cert_expiry = $12,
			updated_at = $13,
			enrolled_at = $14,
			enrollment_token = $15,
			enrollment_token_uses = $16,
			enrollment_token_exp = $17
		WHERE id = $18
	`
	dependsOn := jsonString(agent.DependsOn)
	communicatesWith := jsonString(agent.CommunicatesWith)
	aggregates := jsonString(agent.Aggregates)

	values := []any{
		agent.HostFingerprint,
		agent.EnvironmentID,
		string(agent.AgentType),
		agent.Tier,
		string(agent.HealthStatus),
		agent.LastSeen,
		dependsOn,
		communicatesWith,
		aggregates,
		agent.StartedAt,
		agent.LastHeartbeatAt,
		agent.CertExpiry,
		agent.UpdatedAt,
		agent.EnrolledAt,
		agent.EnrollmentToken,
		agent.EnrollmentTokenUses,
		agent.EnrollmentTokenExp,
		agent.AgentID,
	}

	_, err := r.db.Exec(ctx, query, values...)
	return err
}

// DeleteAgent deletes an agent by ID
func (r *AgentRepository) DeleteAgent(ctx context.Context, agentID string) error {
	query := `DELETE FROM agents WHERE id = $1`
	_, err := r.db.Exec(ctx, query, agentID)
	return err
}

// GetAgentTopology retrieves the complete topology for an agent
func (r *AgentRepository) GetAgentTopology(ctx context.Context, agentID string) (*models.AgentTopology, error) {
	// Get the agent
	agent, err := r.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}

	// Get neighbors (agents that this agent depends on or communicates with)
	neighbors := make(map[string]*models.NeighborInfo)
	dependencies := make(map[string]*models.DependencyInfo)

	// Get neighbors where this agent is the source
	neighborQuery := `
		SELECT target_agent_id, agent_type, health_status, relationship_type, last_seen
		FROM relationships
		WHERE source_agent_id = $1
	`
	rows, err := r.db.Query(ctx, neighborQuery, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var targetID, agentType, healthStatus, relType string
		var lastSeen time.Time
		if err := rows.Scan(&targetID, &agentType, &healthStatus, &relType, &lastSeen); err != nil {
			return nil, err
		}
		neighbors[targetID] = &models.NeighborInfo{
			AgentID:        targetID,
			AgentType:      models.AgentType(agentType),
			HealthStatus:   models.AgentStatus(healthStatus),
			Relationship:   relType,
			LastSeen:       lastSeen,
		}
	}

	// Get dependencies (agents that depend on this agent)
	dependencyQuery := `
		SELECT source_agent_id, agent_type, health_status, relationship_type
		FROM relationships
		WHERE target_agent_id = $1 AND relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
	`
	rows, err = r.db.Query(ctx, dependencyQuery, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var sourceID, agentType, healthStatus, relType string
		if err := rows.Scan(&sourceID, &agentType, &healthStatus, &relType); err != nil {
			return nil, err
		}
		dependencies[sourceID] = &models.DependencyInfo{
			AgentID:        sourceID,
			AgentType:      models.AgentType(agentType),
			HealthStatus:   models.AgentStatus(healthStatus),
			IsCritical:     relType == "DEPENDS_ON",
			TransitiveDepth: 1,
		}
	}

	topology := &models.AgentTopology{
		AgentID:        agent.AgentID,
		Agent:          agent,
		Neighbors:      neighbors,
		Dependencies:   dependencies,
		LastComputedAt: time.Now(),
	}

	return topology, nil
}

// ListAgentsByCluster retrieves all agents in a specific cluster
func (r *AgentRepository) ListAgentsByCluster(ctx context.Context, clusterID string) ([]*models.Agent, error) {
	query := `
		SELECT 
			id, host_fingerprint, environment_id, agent_type, tier, health_status,
			last_seen, depends_on, communicates_with, aggregates,
			started_at, last_heartbeat_at, cert_expiry,
			created_at, updated_at, enrolled_at, enrollment_token, enrollment_token_uses, enrollment_token_exp
		FROM agents
		WHERE environment_id = $1
	`
	rows, err := r.db.Query(ctx, query, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanAgentRows(rows)
}

// CalculateBlastRadius calculates the blast radius of an agent failure
func (r *AgentRepository) CalculateBlastRadius(ctx context.Context, agentID string) (*models.BlastRadiusResult, error) {
	// Get the agent
	agent, err := r.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}

	// Get all agents that depend on this agent (direct impact)
	directQuery := `
		SELECT COUNT(DISTINCT source_agent_id)
		FROM relationships
		WHERE target_agent_id = $1 AND relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
	`
	var directImpact int
	if err := r.db.QueryRow(ctx, directQuery, agentID).Scan(&directImpact); err != nil {
		return nil, err
	}

	// Get all agents that depend on this agent (transitive impact)
	transitiveQuery := `
		SELECT COUNT(DISTINCT r.source_agent_id)
		FROM relationships r
		INNER JOIN relationships r2 ON r.source_agent_id = r2.target_agent_id
		WHERE r.target_agent_id = $1 AND r.relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
		AND r2.relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
	`
	var transitiveImpact int
	if err := r.db.QueryRow(ctx, transitiveQuery, agentID).Scan(&transitiveImpact); err != nil {
		return nil, err
	}

	affectedAgents := make(map[string]*models.AffectedAgentInfo)

	// Get directly affected agents
	rows, err := r.db.Query(ctx, `
		SELECT source_agent_id, agent_type, health_status
		FROM relationships
		WHERE target_agent_id = $1 AND relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
	`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var sourceID, agentType, healthStatus string
		if err := rows.Scan(&sourceID, &agentType, &healthStatus); err != nil {
			return nil, err
		}
		affectedAgents[sourceID] = &models.AffectedAgentInfo{
			AgentID:   sourceID,
			AgentType: models.AgentType(agentType),
			ImpactLevel: "high",
		}
	}

	// Get transitively affected agents
	rows, err = r.db.Query(ctx, `
		SELECT r.source_agent_id, r2.source_agent_id, r.agent_type, r.health_status
		FROM relationships r
		INNER JOIN relationships r2 ON r.source_agent_id = r2.target_agent_id
		WHERE r.target_agent_id = $1 AND r.relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
		AND r2.relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
	`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var sourceID, transitiveID, agentType, healthStatus string
		if err := rows.Scan(&sourceID, &transitiveID, &agentType, &healthStatus); err != nil {
			return nil, err
		}
		if info, ok := affectedAgents[sourceID]; ok {
			info.ImpactLevel = "medium"
		}
	}

	return &models.BlastRadiusResult{
		AgentID:      agent.AgentID,
		DirectImpact: directImpact,
		TransitiveImpact: transitiveImpact,
		TotalImpact:  directImpact + transitiveImpact,
		AffectedAgents: affectedAgents,
	}, nil
}
