// SPDX-License-Identifier: Apache-2.0

package models

import (
	"time"
)

// AgentType defines the type/category of an agent
type AgentType string

const (
	// Agent types
	AgentTypeHost     AgentType = "Host"
	AgentTypeContainer AgentType = "Container"
	AgentTypeK8sNode  AgentType = "K8sNode"
	AgentTypeK8sPod   AgentType = "K8sPod"
	AgentTypeGeneric  AgentType = "Generic"
)

// RelationshipType defines the type of relationship between agents
type AgentRelationshipType string

const (
	// Agent relationship types
	RelDependsOn        AgentRelationshipType = "DEPENDS_ON"       // Agent A requires Agent B to be healthy
	RelCommunicatesWith AgentRelationshipType = "COMMUNICATES_WITH" // Agent A sends/receives messages to/from B
	RelAggregates       AgentRelationshipType = "AGGREGATES"        // Agent A aggregates data from agents B, C, D
	RelDiscovers        AgentRelationshipType = "DISCOVERS"         // Agent A discovers agent B dynamically
)

// AgentStatus defines the current health/status of an agent
type AgentStatus string

const (
	StatusEnrolled   AgentStatus = "enrolled"
	StatusHealthy    AgentStatus = "healthy"
	StatusUnhealthy  AgentStatus = "unhealthy"
	StatusOffline    AgentStatus = "offline"
	StatusDegraded   AgentStatus = "degraded"
)

// Agent represents an enrolled agent in the system
type Agent struct {
	AgentID            string                 `json:"agent_id"`
	HostFingerprint    string                 `json:"host_fingerprint"`
	EnvironmentID      string                 `json:"environment_id"`
	AgentType          AgentType              `json:"agent_type"`
	Tier               int                    `json:"tier"`
	HealthStatus       AgentStatus            `json:"health_status"`
	Capabilities       map[string]any         `json:"capabilities,omitempty"`
	LastSeen           time.Time              `json:"last_seen"`
	DependsOn          []string               `json:"depends_on,omitempty"`
	CommunicatesWith   []string               `json:"communicates_with,omitempty"`
	Aggregates         []string               `json:"aggregates,omitempty"`
	Labels             map[string]string      `json:"labels,omitempty"`
	Attributes         map[string]any         `json:"attributes,omitempty"`
	StartedAt          time.Time              `json:"started_at"`
	LastHeartbeatAt    time.Time              `json:"last_heartbeat_at"`
	CertExpiry         time.Time              `json:"cert_expiry,omitempty"`
	CreatedAt          time.Time              `json:"created_at"`
	UpdatedAt          time.Time              `json:"updated_at"`
	EnrolledAt         time.Time              `json:"enrolled_at,omitempty"`
	EnrollmentToken    string                 `json:"-"` // Not serialized
	EnrollmentTokenUses int                  `json:"-"` // Not serialized
	EnrollmentTokenExp time.Time              `json:"-"` // Not serialized
}

// AgentTopology represents the complete topology data for an agent
type AgentTopology struct {
	AgentID        string                            `json:"agent_id"`
	Agent          *Agent                            `json:"agent"`
	Neighbors      map[string]*NeighborInfo          `json:"neighbors,omitempty"` // Adjacency list
	Dependencies   map[string]*DependencyInfo        `json:"dependencies,omitempty"`
	BlindSpots     []string                          `json:"blind_spots,omitempty"` // Agents we can't reach
	LastComputedAt time.Time                         `json:"last_computed_at"`
}

// NeighborInfo contains information about a neighboring agent
type NeighborInfo struct {
	AgentID        string    `json:"agent_id"`
	AgentType      AgentType `json:"agent_type"`
	HealthStatus   AgentStatus `json:"health_status"`
	Relationship   string     `json:"relationship_type"`
	LastSeen       time.Time  `json:"last_seen"`
	CommunicationLatency float64  `json:"communication_latency_ms,omitempty"`
}

// DependencyInfo contains information about a dependency
type DependencyInfo struct {
	AgentID         string     `json:"agent_id"`
	AgentType       AgentType  `json:"agent_type"`
	HealthStatus    AgentStatus `json:"health_status"`
	IsCritical      bool       `json:"is_critical"`
	TransitiveDepth int        `json:"transitive_depth"`
}

// AgentFilters defines filters for listing agents
type AgentFilters struct {
	EnvironmentID string
	AgentType     AgentType
	Status        AgentStatus
	Tier          int
	Limit         int
	Offset        int
}

// RelationshipFilters defines filters for listing relationships
type RelationshipFilters struct {
	EnvironmentID string
	SourceAgentID string
	TargetAgentID string
	Type          string
	Limit         int
	Offset        int
}

// AgentRelationship represents an agent-to-agent relationship
type AgentRelationship struct {
	ID           string            `json:"id"`
	EnvironmentID string            `json:"environment_id"`
	SourceAgentID string           `json:"source_agent_id"`
	TargetAgentID string           `json:"target_agent_id"`
	Type         AgentRelationshipType `json:"type"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
	Attributes   map[string]any    `json:"attributes,omitempty"`
}

// BlastRadiusResult represents the result of a blast radius calculation
type BlastRadiusResult struct {
	AgentID           string                            `json:"agent_id"`
	DirectImpact      int                               `json:"direct_impact"`
	TransitiveImpact  int                               `json:"transitive_impact"`
	TotalImpact       int                               `json:"total_impact"`
	AffectedAgents    map[string]*AffectedAgentInfo    `json:"affected_agents,omitempty"`
	CriticalPath      []string                         `json:"critical_path,omitempty"`
	EstimatedDowntime time.Duration                    `json:"estimated_downtime,omitempty"`
}

// AffectedAgentInfo contains information about an affected agent
type AffectedAgentInfo struct {
	AgentID         string     `json:"agent_id"`
	AgentType       AgentType  `json:"agent_type"`
	ImpactLevel     string     `json:"impact_level"` // "high", "medium", "low"
	Relationships   []string   `json:"relationships"`
	EstimatedImpact time.Duration `json:"estimated_impact,omitempty"`
}
