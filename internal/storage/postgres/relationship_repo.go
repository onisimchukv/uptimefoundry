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

// RelationshipRepository handles relationship data access
type RelationshipRepository struct {
	db *pgxpool.Pool
}

// NewRelationshipRepository creates a new relationship repository
func NewRelationshipRepository(db *pgxpool.Pool) *RelationshipRepository {
	return &RelationshipRepository{db: db}
}

// scanRelationship scans a database row into an AgentRelationship struct
func scanRelationship(row pgx.Row, rel *models.AgentRelationship) error {
	var id, environmentID, sourceAgentID, targetAgentID, relType string
	var attributes sql.NullString
	var createdAt, updatedAt time.Time

	err := row.Scan(
		&id,
		&environmentID,
		&sourceAgentID,
		&targetAgentID,
		&relType,
		&attributes,
		&createdAt,
		&updatedAt,
	)
	if err != nil {
		return err
	}

	rel.ID = id
	rel.EnvironmentID = environmentID
	rel.SourceAgentID = sourceAgentID
	rel.TargetAgentID = targetAgentID
	rel.Type = models.AgentRelationshipType(relType)
	rel.CreatedAt = createdAt
	rel.UpdatedAt = updatedAt

	if attributes.Valid {
		if err := json.Unmarshal([]byte(attributes.String), &rel.Attributes); err != nil {
			return err
		}
	}

	return nil
}

// scanRelationshipRows scans multiple rows into a slice of AgentRelationship structs
func scanRelationshipRows(rows pgx.Rows) ([]*models.AgentRelationship, error) {
	relationships := make([]*models.AgentRelationship, 0)
	for rows.Next() {
		rel := &models.AgentRelationship{}
		var id, environmentID, sourceAgentID, targetAgentID, relType string
		var attributes sql.NullString
		var createdAt, updatedAt time.Time

		if err := rows.Scan(
			&id,
			&environmentID,
			&sourceAgentID,
			&targetAgentID,
			&relType,
			&attributes,
			&createdAt,
			&updatedAt,
		); err != nil {
			return nil, err
		}

		rel.ID = id
		rel.EnvironmentID = environmentID
		rel.SourceAgentID = sourceAgentID
		rel.TargetAgentID = targetAgentID
		rel.Type = models.AgentRelationshipType(relType)
		rel.CreatedAt = createdAt
		rel.UpdatedAt = updatedAt

		if attributes.Valid {
			if err := json.Unmarshal([]byte(attributes.String), &rel.Attributes); err != nil {
				return nil, err
			}
		}

		relationships = append(relationships, rel)
	}
	return relationships, nil
}

// GetRelationship retrieves a relationship by ID
func (r *RelationshipRepository) GetRelationship(ctx context.Context, id string) (*models.AgentRelationship, error) {
	query := `SELECT id, environment_id, source_agent_id, target_agent_id, type, attributes, created_at, updated_at FROM relationships WHERE id = $1`
	row := r.db.QueryRow(ctx, query, id)
	rel := &models.AgentRelationship{}
	if err := scanRelationship(row, rel); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("relationship not found")
		}
		return nil, err
	}
	return rel, nil
}

// GetRelationshipsByAgent retrieves relationships for a specific agent
func (r *RelationshipRepository) GetRelationshipsByAgent(ctx context.Context, agentID string, source bool) ([]*models.AgentRelationship, error) {
	var query string
	if source {
		query = `SELECT id, environment_id, source_agent_id, target_agent_id, type, attributes, created_at, updated_at FROM relationships WHERE source_agent_id = $1`
	} else {
		query = `SELECT id, environment_id, source_agent_id, target_agent_id, type, attributes, created_at, updated_at FROM relationships WHERE target_agent_id = $1`
	}
	rows, err := r.db.Query(ctx, query, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRelationshipRows(rows)
}

// GetNeighbors retrieves all neighbors (agents connected by relationships) for a given agent
func (r *RelationshipRepository) GetNeighbors(ctx context.Context, agentID string) (map[string]*models.NeighborInfo, error) {
	query := `SELECT target_agent_id, agent_type, health_status, relationship_type, last_seen FROM relationships WHERE source_agent_id = $1`
	rows, err := r.db.Query(ctx, query, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	neighbors := make(map[string]*models.NeighborInfo)
	for rows.Next() {
		var targetID, agentType, healthStatus, relType string
		var lastSeen time.Time
		if err := rows.Scan(&targetID, &agentType, &healthStatus, &relType, &lastSeen); err != nil {
			return nil, err
		}
		neighbors[targetID] = &models.NeighborInfo{
			AgentID:      targetID,
			AgentType:    models.AgentType(agentType),
			HealthStatus: models.AgentStatus(healthStatus),
			Relationship: relType,
			LastSeen:     lastSeen,
		}
	}
	return neighbors, nil
}

// GetDependencies retrieves all agents that depend on the given agent
func (r *RelationshipRepository) GetDependencies(ctx context.Context, agentID string) (map[string]*models.DependencyInfo, error) {
	query := `SELECT source_agent_id, agent_type, health_status, relationship_type FROM relationships WHERE target_agent_id = $1 AND relationship_type IN ('DEPENDS_ON', 'AGGREGATES')`
	rows, err := r.db.Query(ctx, query, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	dependencies := make(map[string]*models.DependencyInfo)
	for rows.Next() {
		var sourceID, agentType, healthStatus, relType string
		if err := rows.Scan(&sourceID, &agentType, &healthStatus, &relType); err != nil {
			return nil, err
		}
		dependencies[sourceID] = &models.DependencyInfo{
			AgentID:         sourceID,
			AgentType:       models.AgentType(agentType),
			HealthStatus:    models.AgentStatus(healthStatus),
			IsCritical:      relType == "DEPENDS_ON",
			TransitiveDepth: 1,
		}
	}
	return dependencies, nil
}

// GetAgentTopology retrieves the complete topology for an agent
func (r *RelationshipRepository) GetAgentTopology(ctx context.Context, agentID string) (*models.AgentTopology, error) {
	// Get neighbors
	neighbors, err := r.GetNeighbors(ctx, agentID)
	if err != nil {
		return nil, err
	}

	// Get dependencies
	dependencies, err := r.GetDependencies(ctx, agentID)
	if err != nil {
		return nil, err
	}

	// Create a dummy agent for the topology
	topology := &models.AgentTopology{
		AgentID:        agentID,
		Neighbors:      neighbors,
		Dependencies:   dependencies,
		LastComputedAt: time.Now(),
	}

	return topology, nil
}

// CalculateBlastRadius calculates the blast radius of an agent failure
func (r *RelationshipRepository) CalculateBlastRadius(ctx context.Context, agentID string) (*models.BlastRadiusResult, error) {
	// Get directly affected agents
	directQuery := `
		SELECT COUNT(DISTINCT source_agent_id)
		FROM relationships
		WHERE target_agent_id = $1 AND relationship_type IN ('DEPENDS_ON', 'AGGREGATES')
	`
	var directImpact int
	if err := r.db.QueryRow(ctx, directQuery, agentID).Scan(&directImpact); err != nil {
		return nil, err
	}

	// Get transitively affected agents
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
			AgentID:     sourceID,
			AgentType:   models.AgentType(agentType),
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
		AgentID:          agentID,
		DirectImpact:     directImpact,
		TransitiveImpact: transitiveImpact,
		TotalImpact:      directImpact + transitiveImpact,
		AffectedAgents:   affectedAgents,
	}, nil
}

// CreateRelationship creates a new relationship
func (r *RelationshipRepository) CreateRelationship(ctx context.Context, rel *models.AgentRelationship) error {
	query := `
		INSERT INTO relationships (
			id, environment_id, source_agent_id, target_agent_id, type, attributes,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id
	`
	attributes := jsonString(rel.Attributes)

	values := []any{
		rel.ID,
		rel.EnvironmentID,
		rel.SourceAgentID,
		rel.TargetAgentID,
		string(rel.Type),
		attributes,
		rel.CreatedAt,
		rel.UpdatedAt,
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

// UpdateRelationship updates an existing relationship
func (r *RelationshipRepository) UpdateRelationship(ctx context.Context, rel *models.AgentRelationship) error {
	query := `
		UPDATE relationships SET
			environment_id = $1,
			source_agent_id = $2,
			target_agent_id = $3,
			type = $4,
			attributes = $5,
			updated_at = $6
		WHERE id = $7
	`
	attributes := jsonString(rel.Attributes)

	values := []any{
		rel.EnvironmentID,
		rel.SourceAgentID,
		rel.TargetAgentID,
		string(rel.Type),
		attributes,
		rel.UpdatedAt,
		rel.ID,
	}

	_, err := r.db.Exec(ctx, query, values...)
	return err
}

// DeleteRelationship deletes a relationship by ID
func (r *RelationshipRepository) DeleteRelationship(ctx context.Context, id string) error {
	query := `DELETE FROM relationships WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id)
	return err
}

// ListRelationships retrieves a paginated list of relationships
func (r *RelationshipRepository) ListRelationships(ctx context.Context, filters *models.RelationshipFilters) ([]*models.AgentRelationship, error) {
	query := `
		SELECT id, environment_id, source_agent_id, target_agent_id, type, attributes, created_at, updated_at
		FROM relationships
		WHERE 1=1
	`
	args := make([]any, 0)
	argIndex := 1

	if filters.EnvironmentID != "" {
		query += fmt.Sprintf(" AND environment_id = $%d", argIndex)
		args = append(args, filters.EnvironmentID)
		argIndex++
	}
	if filters.SourceAgentID != "" {
		query += fmt.Sprintf(" AND source_agent_id = $%d", argIndex)
		args = append(args, filters.SourceAgentID)
		argIndex++
	}
	if filters.TargetAgentID != "" {
		query += fmt.Sprintf(" AND target_agent_id = $%d", argIndex)
		args = append(args, filters.TargetAgentID)
		argIndex++
	}
	if filters.Type != "" {
		query += fmt.Sprintf(" AND type = $%d", argIndex)
		args = append(args, filters.Type)
	}

	query += " ORDER BY id LIMIT $1 OFFSET $2"
	args = append(args, filters.Limit, filters.Offset)

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRelationshipRows(rows)
}

// ListRelationshipsByType retrieves all relationships of a specific type
func (r *RelationshipRepository) ListRelationshipsByType(ctx context.Context, relType string) ([]*models.AgentRelationship, error) {
	query := `
		SELECT id, environment_id, source_agent_id, target_agent_id, type, attributes, created_at, updated_at
		FROM relationships
		WHERE type = $1
		ORDER BY id
	`
	rows, err := r.db.Query(ctx, query, relType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRelationshipRows(rows)
}

// ListRelationshipsByCluster retrieves all relationships in a specific cluster (environment)
func (r *RelationshipRepository) ListRelationshipsByCluster(ctx context.Context, clusterID string) ([]*models.AgentRelationship, error) {
	query := `
		SELECT 
			id, environment_id, source_agent_id, target_agent_id, relationship_type, attributes,
			created_at, updated_at
		FROM relationships
		WHERE environment_id = $1
	`
	rows, err := r.db.Query(ctx, query, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRelationshipRows(rows)
}

// GetRelationshipCount returns the total count of relationships
func (r *RelationshipRepository) GetRelationshipCount(ctx context.Context) (int64, error) {
	query := `SELECT COUNT(*) FROM relationships`
	var count int64
	err := r.db.QueryRow(ctx, query).Scan(&count)
	return count, err
}
