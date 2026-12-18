// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// BroadcastManager handles real-time event broadcasting
type BroadcastManager struct {
	server       *Server
	eventBus     *EventBus
	broadcasters map[string]func([]byte)
	mu           sync.RWMutex
	logger       *slog.Logger
}

// EventBus manages event channels for pub/sub
type EventBus struct {
	topologyChan chan TopologyEvent
	incidentChan chan IncidentEvent
	agentChan    chan AgentEvent
	mu           sync.RWMutex
}

// TopologyEvent represents a topology change event
type TopologyEvent struct {
	EventType  string                 `json:"event_type"`
	ClusterID  string                 `json:"cluster_id"`
	Nodes      []*models.Agent        `json:"nodes,omitempty"`
	Edges      []*models.AgentRelationship `json:"edges,omitempty"`
	Timestamp  time.Time              `json:"timestamp"`
	Version    string                 `json:"version"`
}

// IncidentEvent represents an incident event
type IncidentEvent struct {
	EventType string                 `json:"event_type"`
	Incident  *models.Incident       `json:"incident,omitempty"`
	Data      map[string]interface{} `json:"data,omitempty"`
	Timestamp time.Time              `json:"timestamp"`
}

// AgentEvent represents an agent event
type AgentEvent struct {
	EventType string                 `json:"event_type"`
	Agent     *models.Agent          `json:"agent,omitempty"`
	AgentID   string                 `json:"agent_id,omitempty"`
	Data      map[string]interface{} `json:"data,omitempty"`
	Timestamp time.Time              `json:"timestamp"`
}

// NewBroadcastManager creates a new broadcast manager
func NewBroadcastManager(server *Server, logger *slog.Logger) *BroadcastManager {
	return &BroadcastManager{
		server:       server,
		eventBus: &EventBus{
			topologyChan: make(chan TopologyEvent, 100),
			incidentChan: make(chan IncidentEvent, 100),
			agentChan:    make(chan AgentEvent, 100),
		},
		broadcasters: make(map[string]func([]byte)),
		logger:       logger,
	}
}

// Subscribe subscribes to an event type
func (bm *BroadcastManager) Subscribe(eventType string, handler func([]byte)) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.broadcasters[eventType] = handler
}

// Unsubscribe unsubscribes from an event type
func (bm *BroadcastManager) Unsubscribe(eventType string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	delete(bm.broadcasters, eventType)
}

// BroadcastTopology broadcasts a topology event
func (bm *BroadcastManager) BroadcastTopology(ctx context.Context, event TopologyEvent) {
	bm.eventBus.topologyChan <- event
}

// BroadcastIncident broadcasts an incident event
func (bm *BroadcastManager) BroadcastIncident(ctx context.Context, event IncidentEvent) {
	bm.eventBus.incidentChan <- event
}

// BroadcastAgent broadcasts an agent event
func (bm *BroadcastManager) BroadcastAgent(ctx context.Context, event AgentEvent) {
	bm.eventBus.agentChan <- event
}

// Start starts the broadcast manager
func (bm *BroadcastManager) Start(ctx context.Context) {
	go bm.processTopologyEvents(ctx)
	go bm.processIncidentEvents(ctx)
	go bm.processAgentEvents(ctx)
}

// processTopologyEvents processes topology events
func (bm *BroadcastManager) processTopologyEvents(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-bm.eventBus.topologyChan:
			if !ok {
				return
			}
			bm.broadcastTopologyEvent(event)
		case <-ticker.C:
			// Periodic topology sync
			bm.syncTopology(ctx)
		}
	}
}

// processIncidentEvents processes incident events
func (bm *BroadcastManager) processIncidentEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-bm.eventBus.incidentChan:
			if !ok {
				return
			}
			bm.broadcastIncidentEvent(event)
		}
	}
}

// processAgentEvents processes agent events
func (bm *BroadcastManager) processAgentEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-bm.eventBus.agentChan:
			if !ok {
				return
			}
			bm.broadcastAgentEvent(event)
		}
	}
}

// broadcastTopologyEvent broadcasts a topology event
func (bm *BroadcastManager) broadcastTopologyEvent(event TopologyEvent) {
	payload, _ := json.Marshal(event)
	bm.server.broadcastToSubscribers("topology:update", payload)
	bm.logger.Debug("broadcasted topology event", slog.Any("event", event))
}

// broadcastIncidentEvent broadcasts an incident event
func (bm *BroadcastManager) broadcastIncidentEvent(event IncidentEvent) {
	payload, _ := json.Marshal(event)
	bm.server.broadcastToSubscribers("incident:update", payload)
	bm.logger.Debug("broadcasted incident event", slog.Any("event", event))
}

// broadcastAgentEvent broadcasts an agent event
func (bm *BroadcastManager) broadcastAgentEvent(event AgentEvent) {
	payload, _ := json.Marshal(event)
	bm.server.broadcastToSubscribers("agent:update", payload)
	bm.logger.Debug("broadcasted agent event", slog.Any("event", event))
}

// syncTopology performs periodic topology sync
func (bm *BroadcastManager) syncTopology(ctx context.Context) {
	// This would fetch latest topology and broadcast deltas
	// For now, just log
	bm.logger.Debug("periodic topology sync")
}

// ============================================================================
// REAL-TIME TOPOLOGY DELTA SYNC
// ============================================================================

// TopologySyncer handles real-time topology delta synchronization
type TopologySyncer struct {
	broadcastManager *BroadcastManager
	agentRepo        *postgres.AgentRepository
	relRepo          *postgres.RelationshipRepository
	cache            *TopologyCache
	logger           *slog.Logger
}

// TopologyCache caches topology snapshots
type TopologyCache struct {
	mu      sync.RWMutex
	snapshots map[string]*TopologySnapshot
	ttl     time.Duration
}

// TopologySnapshot represents a cached topology snapshot
type TopologySnapshot struct {
	ClusterID string
	Nodes     map[string]*models.Agent
	Edges     map[string]*models.AgentRelationship
	Timestamp time.Time
}

// NewTopologySyncer creates a new topology syncer
func NewTopologySyncer(bm *BroadcastManager, agentRepo *postgres.AgentRepository, relRepo *postgres.RelationshipRepository, logger *slog.Logger) *TopologySyncer {
	return &TopologySyncer{
		broadcastManager: bm,
		agentRepo:        agentRepo,
		relRepo:          relRepo,
		cache: &TopologyCache{
			snapshots: make(map[string]*TopologySnapshot),
			ttl:       30 * time.Second,
		},
		logger: logger,
	}
}

// SyncTopologySyncs topology and broadcasts deltas
func (ts *TopologySyncer) SyncTopology(ctx context.Context, clusterID string) {
	current, err := ts.getSnapshot(ctx, clusterID)
	if err != nil {
		ts.logger.Error("failed to get current snapshot", slog.Any("error", err))
		return
	}

	// Fetch latest data
	agents, err := ts.agentRepo.ListAgentsByCluster(ctx, clusterID)
	if err != nil {
		ts.logger.Error("failed to fetch agents", slog.Any("error", err))
		return
	}

	relationships, err := ts.relRepo.ListRelationshipsByCluster(ctx, clusterID)
	if err != nil {
		ts.logger.Error("failed to fetch relationships", slog.Any("error", err))
		return
	}

	// Build new snapshot
	newSnapshot := &TopologySnapshot{
		ClusterID: clusterID,
		Nodes:     make(map[string]*models.Agent),
		Edges:     make(map[string]*models.AgentRelationship),
		Timestamp: time.Now(),
	}

	for _, agent := range agents {
		newSnapshot.Nodes[agent.AgentID] = agent
	}

	for _, rel := range relationships {
		newSnapshot.Edges[rel.ID] = rel
	}

	// Calculate deltas
	deltas := ts.calculateDeltas(current, newSnapshot)

	// Broadcast deltas
	if len(deltas.nodesAdded) > 0 || len(deltas.nodesRemoved) > 0 || len(deltas.edgesAdded) > 0 || len(deltas.edgesRemoved) > 0 {
		event := TopologyEvent{
			EventType:  "topology:delta",
			ClusterID:  clusterID,
			Nodes:      deltas.nodesAdded,
			Edges:      deltas.edgesAdded,
			Timestamp:  time.Now(),
			Version:    ts.cache.version,
		}
		ts.broadcastManager.BroadcastTopology(ctx, event)
	}

	// Update cache
	ts.cache.snapshots[clusterID] = newSnapshot
}

// calculateDeltas calculates the differences between two snapshots
func (ts *TopologySyncer) calculateDeltas(old, new *TopologySnapshot) Deltas {
	return Deltas{
		nodesAdded:     ts.diffSets(old.Nodes, new.Nodes),
		nodesRemoved:   ts.diffSets(new.Nodes, old.Nodes),
		edgesAdded:     ts.diffSets(old.Edges, new.Edges),
		edgesRemoved:   ts.diffSets(new.Edges, old.Edges),
	}
}

// diffSets calculates the difference between two sets
func (ts *TopologySyncer) diffSets(old, new map[string]*models.Agent) []*models.Agent {
	var added []*models.Agent
	for id, node := range new {
		if _, exists := old[id]; !exists {
			added = append(added, node)
		}
	}
	return added
}

// getSnapshot retrieves or creates a snapshot
func (ts *TopologySyncer) getSnapshot(ctx context.Context, clusterID string) (*TopologySnapshot, error) {
	ts.cache.mu.RLock()
	defer ts.cache.mu.RUnlock()

	if snapshot, ok := ts.cache.snapshots[clusterID]; ok {
		// Check TTL
		if time.Since(snapshot.Timestamp) < ts.cache.ttl {
			return snapshot, nil
		}
	}

	// Create new snapshot
	snapshot := &TopologySnapshot{
		ClusterID: clusterID,
		Nodes:     make(map[string]*models.Agent),
		Edges:     make(map[string]*models.AgentRelationship),
		Timestamp: time.Now(),
	}

	// Fetch data (simplified)
	agents, _ := ts.agentRepo.ListAgentsByCluster(ctx, clusterID)
	for _, agent := range agents {
		snapshot.Nodes[agent.AgentID] = agent
	}

	ts.cache.snapshots[clusterID] = snapshot
	return snapshot, nil
}

// Deltas represents topology changes
type Deltas struct {
	nodesAdded     []*models.Agent
	nodesRemoved   []*models.Agent
	edgesAdded     []*models.AgentRelationship
	edgesRemoved   []*models.AgentRelationship
}

// ============================================================================
// REAL-TIME INCIDENT NOTIFICATIONS
// ============================================================================

// IncidentNotifier handles real-time incident notifications
type IncidentNotifier struct {
	broadcastManager *BroadcastManager
	incidentRepo     *postgres.IncidentRepo
	logger           *slog.Logger
}

// NewIncidentNotifier creates a new incident notifier
func NewIncidentNotifier(bm *BroadcastManager, incidentRepo *postgres.IncidentRepo, logger *slog.Logger) *IncidentNotifier {
	return &IncidentNotifier{
		broadcastManager: bm,
		incidentRepo:     incidentRepo,
		logger:           logger,
	}
}

// NotifyIncident notifies subscribers of an incident
func (in *IncidentNotifier) NotifyIncident(ctx context.Context, incident *models.Incident, eventType string) {
	event := IncidentEvent{
		EventType: eventType,
		Incident:  incident,
		Timestamp: time.Now(),
	}

	in.broadcastManager.BroadcastIncident(ctx, event)
	in.logger.Info("broadcasted incident notification",
		slog.String("event_type", eventType),
		slog.String("incident_id", incident.ID),
	)
}

// SubscribeToIncidents subscribes to incident events
func (in *IncidentNotifier) SubscribeToIncidents(handler func([]byte)) {
	in.broadcastManager.Subscribe("incident:update", handler)
}

// ============================================================================
// REAL-TIME AGENT HEARTBEAT STREAMING
// ============================================================================

// AgentHeartbeatStreamer handles real-time agent heartbeat streaming
type AgentHeartbeatStreamer struct {
	broadcastManager *BroadcastManager
	agentRepo        *postgres.AgentRepository
	relRepo          *postgres.RelationshipRepository
	cache            map[string]*AgentHealth
	mu               sync.RWMutex
	logger           *slog.Logger
	tickerInterval   time.Duration
}

// AgentHealth tracks agent health status
type AgentHealth struct {
	AgentID       string
	HealthStatus  models.AgentStatus
	LastHeartbeat time.Time
	LastSeen      time.Time
	Uptime        time.Duration
}

// NewAgentHeartbeatStreamer creates a new heartbeat streamer
func NewAgentHeartbeatStreamer(bm *BroadcastManager, agentRepo *postgres.AgentRepository, relRepo *postgres.RelationshipRepository, logger *slog.Logger, tickerInterval time.Duration) *AgentHeartbeatStreamer {
	return &AgentHeartbeatStreamer{
		broadcastManager: bm,
		agentRepo:        agentRepo,
		relRepo:          relRepo,
		cache:            make(map[string]*AgentHealth),
		logger:           logger,
		tickerInterval:   tickerInterval,
	}
}

// Start starts the heartbeat streamer
func (ahs *AgentHeartbeatStreamer) Start(ctx context.Context) {
	ticker := time.NewTicker(ahs.tickerInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ahs.updateAgentHealth(ctx)
		}
	}
}

// updateAgentHealth updates agent health and broadcasts changes
func (ahs *AgentHeartbeatStreamer) updateAgentHealth(ctx context.Context) {
	agents, err := ahs.agentRepo.ListAgents(ctx, nil)
	if err != nil {
		ahs.logger.Error("failed to list agents", slog.Any("error", err))
		return
	}

	changes := make(map[string]bool)

	for _, agent := range agents {
		// Update last seen
		agent.LastSeen = time.Now()
		agent.LastHeartbeatAt = time.Now()

		// Update health status based on last heartbeat
		if time.Since(agent.LastHeartbeatAt) > 30*time.Second {
			agent.HealthStatus = models.StatusUnhealthy
		} else {
			agent.HealthStatus = models.StatusHealthy
		}

		// Check if status changed
		// (simplified - would need to compare with previous state)
		if agent.HealthStatus != models.StatusHealthy {
			changes[agent.AgentID] = true
		}

		// Update cache
		ahs.mu.Lock()
		if _, exists := ahs.cache[agent.AgentID]; !exists {
			ahs.cache[agent.AgentID] = &AgentHealth{
				AgentID:       agent.AgentID,
				HealthStatus:  agent.HealthStatus,
				LastHeartbeat: agent.LastHeartbeatAt,
				LastSeen:      agent.LastSeen,
				Uptime:        time.Since(agent.StartedAt),
			}
		}
		ahs.cache[agent.AgentID].HealthStatus = agent.HealthStatus
		ahs.cache[agent.AgentID].LastHeartbeat = agent.LastHeartbeatAt
		ahs.cache[agent.AgentID].LastSeen = agent.LastSeen
		ahs.cache[agent.AgentID].Uptime = time.Since(agent.StartedAt)
		ahs.mu.Unlock()
	}

	// Broadcast changes
	for agentID := range changes {
		event := AgentEvent{
			EventType: "agent:health_change",
			AgentID:   agentID,
			Timestamp: time.Now(),
		}
		ahs.broadcastManager.BroadcastAgent(ctx, event)
	}
}
