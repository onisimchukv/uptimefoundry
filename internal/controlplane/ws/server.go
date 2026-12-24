// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/topology"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// Config configures the WebSocket server
type Config struct {
	Enabled   bool
	Host      string
	Port      int
	Heartbeat int // seconds
}

// Connection represents a WebSocket connection
type Connection struct {
	ID           string
	ConnectedAt  time.Time
	LastActivity time.Time
	Subscriptions map[string]chan []byte
	mu           sync.RWMutex
}

// Server handles WebSocket connections and real-time updates
type Server struct {
	config       Config
	connections  map[string]*Connection
	connectionsMu sync.RWMutex
	topologySvc  *topology.TopologyService
	agentRepo    *postgres.AgentRepository
	relRepo      *postgres.RelationshipRepository
	incidentRepo *postgres.IncidentRepo
	logger       *slog.Logger
	upgrader     websocket.Upgrader

	// Real-time components
	broadcastManager *ws.BroadcastManager
	topologySyncer   *ws.TopologySyncer
	incidentNotifier *ws.IncidentNotifier
	heartbeatStreamer *ws.AgentHeartbeatStreamer
	reconnectionMgr  *ws.ReconnectionManager
	messageQueue     *ws.MessageQueue
	reliableDelivery *ws.ReliableDelivery
	healthMonitor    *ws.ConnectionHealthMonitor
	auth             *ws.WebSocketAuth
}

// NewServer creates a new WebSocket server
func NewServer(
	config Config,
	topologySvc *topology.TopologyService,
	agentRepo *postgres.AgentRepository,
	relRepo *postgres.RelationshipRepository,
	incidentRepo *postgres.IncidentRepo,
	logger *slog.Logger,
) *Server {
	return &Server{
		config:       config,
		connections:  make(map[string]*Connection),
		topologySvc:  topologySvc,
		agentRepo:    agentRepo,
		relRepo:      relRepo,
		incidentRepo: incidentRepo,
		logger:       logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				// Allow connections from same origin
				origin := r.Header.Get("Origin")
				return origin == "https://localhost:8080" || origin == "http://localhost:8080" || origin == ""
			},
		},
		// Initialize real-time components
		broadcastManager: ws.NewBroadcastManager(nil, logger),
		messageQueue:     ws.NewMessageQueue(1000),
		reconnectionMgr:  ws.NewReconnectionManager(logger),
		healthMonitor:    ws.NewConnectionHealthMonitor(30*time.Second, logger),
	}
}

// Start starts the WebSocket server
func (s *Server) Start(ctx context.Context) error {
	if !s.config.Enabled {
		s.logger.Info("WebSocket server is disabled")
		return nil
	}

	addr := s.config.Host + ":" + s.config.Port

	s.logger.Info("starting WebSocket server", slog.String("addr", addr))

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.handleWS)

	server := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	// Start real-time components
	go s.broadcastManager.Start(ctx)
	go s.startTopologySyncer(ctx)
	go s.startIncidentNotifier(ctx)
	go s.startHeartbeatStreamer(ctx)
	go s.startReliableDelivery(ctx)
	go s.startHealthMonitor(ctx)

	go s.heartbeatLoop(ctx)

	return server.ListenAndServe()
}

// Stop stops the WebSocket server
func (s *Server) Stop(ctx context.Context) error {
	s.logger.Info("shutting down WebSocket server")
	return nil
}

// handleWS handles WebSocket connections
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Error("WebSocket upgrade failed", slog.Any("error", err))
		return
	}

	connID := generateConnectionID()
	connection := &Connection{
		ID:            connID,
		ConnectedAt:   time.Now(),
		LastActivity:  time.Now(),
		Subscriptions: make(map[string]chan []byte),
	}

	s.connectionsMu.Lock()
	s.connections[connID] = connection
	s.connectionsMu.Unlock()

	s.logger.Info("WebSocket connection established", slog.String("conn_id", connID))

	defer func() {
		s.connectionsMu.Lock()
		delete(s.connections, connID)
		s.connectionsMu.Unlock()
		s.logger.Info("WebSocket connection closed", slog.String("conn_id", connID))
	}()

	// Handle messages
	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				s.logger.Error("WebSocket read error", slog.Any("error", err))
			}
			break
		}

		var msg map[string]interface{}
		if err := json.Unmarshal(message, &msg); err != nil {
			s.logger.Error("Invalid WebSocket message", slog.Any("error", err))
			continue
		}

		s.handleMessage(connID, msg)
	}
}

// handleMessage processes incoming WebSocket messages
func (s *Server) handleMessage(connID string, msg map[string]interface{}) {
	typeReq, ok := msg["type"].(string)
	if !ok {
		return
	}

	switch typeReq {
	case "subscribe":
		s.handleSubscribe(connID, msg)
	case "unsubscribe":
		s.handleUnsubscribe(connID, msg)
	case "get_topology":
		s.handleGetTopology(connID, msg)
	case "ping":
		s.sendPong(connID)
	default:
		s.logger.Debug("Unknown message type", slog.String("type", typeReq))
	}
}

// handleSubscribe handles subscription requests
func (s *Server) handleSubscribe(connID string, msg map[string]interface{}) {
	subType, ok := msg["event"].(string)
	if !ok {
		return
	}

	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()

	conn, exists := s.connections[connID]
	if !exists {
		return
	}

	if _, exists := conn.Subscriptions[subType]; !exists {
		conn.Subscriptions[subType] = make(chan []byte, 100)
	}

	s.logger.Debug("Subscription created", slog.String("conn_id", connID), slog.String("event", subType))
}

// handleUnsubscribe handles unsubscription requests
func (s *Server) handleUnsubscribe(connID string, msg map[string]interface{}) {
	subType, ok := msg["event"].(string)
	if !ok {
		return
	}

	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()

	conn, exists := s.connections[connID]
	if !exists {
		return
	}

	if ch, ok := conn.Subscriptions[subType]; ok {
		close(ch)
		delete(conn.Subscriptions, subType)
		s.logger.Debug("Subscription removed", slog.String("conn_id", connID), slog.String("event", subType))
	}
}

// handleGetTopology handles topology subscription requests
func (s *Server) handleGetTopology(connID string, msg map[string]interface{}) {
	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()

	conn, exists := s.connections[connID]
	if !exists {
		return
	}

	clusterID := "default"
	if cid, ok := msg["cluster_id"].(string); ok {
		clusterID = cid
	}

	// Get current topology
	ctx := context.Background()
	topologyData, err := s.topologySvc.GetTopology(ctx, clusterID, "graph", 2)
	if err != nil {
		s.logger.Error("Failed to get topology", slog.Any("error", err))
		return
	}

	// Convert to frontend format
	payload, err := convertToTopologyResponse(topologyData)
	if err != nil {
		s.logger.Error("Failed to convert topology response", slog.Any("error", err))
		return
	}

	payloadJSON, _ := json.Marshal(payload)

	// Broadcast to all subscribers
	s.broadcastToSubscribers("topology:update", payloadJSON)
}

// broadcastToSubscribers broadcasts a message to all subscribers of an event type
func (s *Server) broadcastToSubscribers(eventType string, payload []byte) {
	s.connectionsMu.RLock()
	defer s.connectionsMu.RUnlock()

	for _, conn := range s.connections {
		if ch, ok := conn.Subscriptions[eventType]; ok {
			select {
			case ch <- payload:
			default:
				s.logger.Warn("WebSocket channel full, dropping message", slog.String("event", eventType))
			}
		}
	}
}

// sendPong sends a pong response
func (s *Server) sendPong(connID string) {
	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()

	conn, exists := s.connections[connID]
	if !exists {
		return
	}

	conn.LastActivity = time.Now()
	s.sendToConnection(connID, map[string]string{"status": "pong"})
}

// sendToConnection sends a message to a specific connection
func (s *Server) sendToConnection(connID string, message map[string]interface{}) {
	s.connectionsMu.RLock()
	defer s.connectionsMu.RUnlock()

	conn, exists := s.connections[connID]
	if !exists {
		return
	}

	for _, ch := range conn.Subscriptions {
		select {
		case ch <- []byte(jsonEncode(message)):
		default:
		}
	}
}

// convertToTopologyResponse converts backend topology to frontend format
func convertToTopologyResponse(topology *topology.TopologyResponse) (map[string]interface{}, error) {
	// Convert agents to nodes
	nodes := make([]map[string]interface{}, 0, len(topology.Nodes))
	for _, agent := range topology.Nodes {
		node := map[string]interface{}{
			"id":       agent.AgentID,
			"type":     agent.AgentType,
			"label":    agent.HostFingerprint,
			"status":   agent.HealthStatus,
			"metadata": make(map[string]interface{}),
		}
		node["metadata"].(map[string]interface{})["hostname"] = agent.HostFingerprint
		node["metadata"].(map[string]interface{})["environment_id"] = agent.EnvironmentID
		node["metadata"].(map[string]interface{})["agent_type"] = agent.AgentType
		node["metadata"].(map[string]interface{})["tier"] = agent.Tier
		node["metadata"].(map[string]interface{})["health_status"] = agent.HealthStatus
		nodes = append(nodes, node)
	}

	// Convert relationships to edges
	edges := make([]map[string]interface{}, 0, len(topology.Edges))
	for _, rel := range topology.Edges {
		edge := map[string]interface{}{
			"source":   rel.SourceAgentID,
			"target":   rel.TargetAgentID,
			"type":     rel.Type,
			"metadata": make(map[string]interface{}),
		}
		edge["metadata"].(map[string]interface{})["description"] = rel.Attributes
		edges = append(edges, edge)
	}

	// Build response
	response := map[string]interface{}{
		"nodes":    nodes,
		"edges":    edges,
		"metadata": map[string]interface{}{
			"cluster_id":   topology.Metadata.ClusterID,
			"last_updated": time.Now().UTC().Format(time.RFC3339),
			"version":      "1.0.0",
		},
	}

	return response, nil
}

func jsonEncode(v interface{}) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// generateConnectionID generates a unique connection ID
func generateConnectionID() string {
	return time.Now().Format("20060102150405.999") + "-" + generateRandomString(8)
}

func generateRandomString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[time.Now().UnixNano()%int64(len(letters))]
	}
	return string(b)
}

// heartbeatLoop sends periodic heartbeats to all connections
func (s *Server) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(s.config.Heartbeat) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.connectionsMu.RLock()
			for _, conn := range s.connections {
				conn.LastActivity = time.Now()
			}
			s.connectionsMu.RUnlock()
		}
	}
}

// ============================================================================
// REAL-TIME COMPONENT START METHODS
// ============================================================================

// startTopologySyncer starts the topology syncer
func (s *Server) startTopologySyncer(ctx context.Context) {
	ts := NewTopologySyncer(
		s.broadcastManager,
		s.agentRepo,
		s.relRepo,
		s.logger,
	)
	go ts.SyncTopology(ctx, "")
	s.logger.Info("topology syncer started")
}

// startIncidentNotifier starts the incident notifier
func (s *Server) startIncidentNotifier(ctx context.Context) {
	in := NewIncidentNotifier(
		s.broadcastManager,
		incidentRepo,
		s.logger,
	)
	in.SubscribeToIncidents(func(msg []byte) {
		s.broadcastManager.Broadcast(msg)
	})
	s.logger.Info("incident notifier started")
}

// startHeartbeatStreamer starts the heartbeat streamer
func (s *Server) startHeartbeatStreamer(ctx context.Context) {
	ahs := NewAgentHeartbeatStreamer(
		s.broadcastManager,
		s.agentRepo,
		s.relRepo,
		s.logger,
		5*time.Second,
	)
	go ahs.Start(ctx)
	s.logger.Info("heartbeat streamer started")
}

// startReliableDelivery starts the reliable delivery processor
func (s *Server) startReliableDelivery(ctx context.Context) {
	rd := NewReliableDelivery(
		s.messageQueue,
		s.logger,
	)
	go rd.Start(ctx)
	s.logger.Info("reliable delivery started")
}

// startHealthMonitor starts the connection health monitor
func (s *Server) startHealthMonitor(ctx context.Context) {
	hm := s.healthMonitor
	go hm.Start(ctx)
	s.logger.Info("health monitor started")
}
