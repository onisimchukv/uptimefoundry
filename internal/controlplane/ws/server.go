// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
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
	ID            string
	ConnectedAt   time.Time
	LastActivity  time.Time
	Subscriptions map[string]struct{}
	send          chan []byte
	done          chan struct{}
	closeOnce     sync.Once
	mu            sync.RWMutex
}

func (c *Connection) touch() {
	c.mu.Lock()
	c.LastActivity = time.Now()
	c.mu.Unlock()
}

func (c *Connection) close() {
	c.closeOnce.Do(func() {
		close(c.done)
	})
}

// Server handles WebSocket connections and real-time updates
type Server struct {
	config        Config
	connections   map[string]*Connection
	connectionsMu sync.RWMutex
	topologySvc  *topology.TopologyService
	agentRepo    *postgres.AgentRepository
	relRepo      *postgres.RelationshipRepository
	incidentRepo *postgres.IncidentRepo
	logger       *slog.Logger
	upgrader       websocket.Upgrader
	allowedOrigins map[string]bool
	originsMu      sync.RWMutex
	tickets        *TicketStore
	httpServer     *http.Server
	serverMu       sync.Mutex

	// Real-time components
	broadcastManager  *BroadcastManager
	topologySyncer    *TopologySyncer
	incidentNotifier  *IncidentNotifier
	heartbeatStreamer *AgentHeartbeatStreamer
	reconnectionMgr   *ReconnectionManager
	messageQueue      *MessageQueue
	reliableDelivery  *ReliableDelivery
	healthMonitor     *ConnectionHealthMonitor
	auth              *WebSocketAuth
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
	if logger == nil {
		logger = slog.Default()
	}
	if config.Heartbeat <= 0 {
		config.Heartbeat = 30
	}
	s := &Server{
		config:       config,
		connections:  make(map[string]*Connection),
		topologySvc:  topologySvc,
		agentRepo:    agentRepo,
		relRepo:      relRepo,
		incidentRepo: incidentRepo,
		logger:       logger,
		allowedOrigins: map[string]bool{
			"http://localhost:8080":  true,
			"https://localhost:8080": true,
			"http://127.0.0.1:8080":  true,
			"https://127.0.0.1:8080": true,
			"http://localhost:3000":  true,
			"http://127.0.0.1:3000":  true,
		},
		tickets:         NewTicketStore(),
		messageQueue:    NewMessageQueue(1000),
		reconnectionMgr: NewReconnectionManager(logger),
		healthMonitor:   NewConnectionHealthMonitor(30*time.Second, logger),
	}
	s.upgrader = websocket.Upgrader{
		CheckOrigin: s.checkOrigin,
	}
	s.broadcastManager = NewBroadcastManager(s, logger)
	return s
}

func (s *Server) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	s.originsMu.RLock()
	defer s.originsMu.RUnlock()
	if s.allowedOrigins["*"] {
		return true
	}
	return s.allowedOrigins[origin]
}

// SetAllowedOrigins replaces the CORS/Origin allowlist for WebSocket upgrades.
func (s *Server) SetAllowedOrigins(origins []string) {
	if len(origins) == 0 {
		return
	}
	m := make(map[string]bool, len(origins))
	for _, o := range origins {
		m[o] = true
	}
	s.originsMu.Lock()
	s.allowedOrigins = m
	s.originsMu.Unlock()
}

// TicketStore returns the server's single-use WebSocket ticket store.
func (s *Server) TicketStore() *TicketStore {
	return s.tickets
}

// StartBackground launches the WebSocket broadcast/sync background loops without binding a separate port.
func (s *Server) StartBackground(ctx context.Context) {
	go s.broadcastManager.Start(ctx)
	go s.startTopologySyncer(ctx)
	go s.startIncidentNotifier(ctx)
	go s.startHeartbeatStreamer(ctx)
	go s.startReliableDelivery(ctx)
	go s.startHealthMonitor(ctx)
	go s.heartbeatLoop(ctx)
}

// SetAuth configures JWT authentication for WebSocket upgrades.
func (s *Server) SetAuth(auth *WebSocketAuth) {
	s.auth = auth
}

// Start starts the WebSocket server
func (s *Server) Start(ctx context.Context) error {
	if !s.config.Enabled {
		s.logger.Info("WebSocket server is disabled")
		return nil
	}

	addr := fmt.Sprintf("%s:%d", s.config.Host, s.config.Port)

	s.logger.Info("starting WebSocket server", slog.String("addr", addr))

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.HandleWS)

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.serverMu.Lock()
	s.httpServer = server
	s.serverMu.Unlock()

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

// Stop gracefully stops the WebSocket server
func (s *Server) Stop(ctx context.Context) error {
	s.logger.Info("shutting down WebSocket server")
	s.connectionsMu.Lock()
	for id, conn := range s.connections {
		conn.close()
		delete(s.connections, id)
	}
	s.connectionsMu.Unlock()

	s.serverMu.Lock()
	srv := s.httpServer
	s.serverMu.Unlock()
	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}

// HandleWS handles WebSocket connections.
// When SetAuth is configured, clients must present either a valid single-use ?ticket=<token>
// or an Authorization: Bearer <jwt> header.
func (s *Server) HandleWS(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if ticket := r.URL.Query().Get("ticket"); ticket != "" {
			if _, err := s.tickets.Consume(ticket); err != nil {
				http.Error(w, `{"error":"unauthorized: invalid or expired websocket ticket"}`, http.StatusUnauthorized)
				return
			}
		} else {
			headers := map[string]string{
				"Authorization": r.Header.Get("Authorization"),
			}
			if _, err := s.auth.Authenticate(headers); err != nil {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
		}
	}

	wsConn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Error("WebSocket upgrade failed", slog.Any("error", err))
		return
	}
	defer wsConn.Close()

	connID := generateConnectionID()
	now := time.Now()
	connection := &Connection{
		ID:            connID,
		ConnectedAt:   now,
		LastActivity:  now,
		Subscriptions: make(map[string]struct{}),
		send:          make(chan []byte, 128),
		done:          make(chan struct{}),
	}

	s.connectionsMu.Lock()
	s.connections[connID] = connection
	s.connectionsMu.Unlock()
	s.healthMonitor.AddConnection(connID, connection)

	s.logger.Info("WebSocket connection established", slog.String("conn_id", connID))

	// Writer goroutine ensures serialized writes to wsConn.
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-connection.done:
				return
			case payload := <-connection.send:
				_ = wsConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := wsConn.WriteMessage(websocket.TextMessage, payload); err != nil {
					s.logger.Debug("WebSocket write error", slog.String("conn_id", connID), slog.Any("error", err))
					return
				}
			}
		}
	}()

	defer func() {
		connection.close()
		s.healthMonitor.RemoveConnection(connID)
		s.connectionsMu.Lock()
		delete(s.connections, connID)
		s.connectionsMu.Unlock()
		<-writerDone
		s.logger.Info("WebSocket connection closed", slog.String("conn_id", connID))
	}()

	// Handle incoming messages
	for {
		_, message, err := wsConn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				s.logger.Error("WebSocket read error", slog.Any("error", err))
			}
			break
		}

		connection.touch()

		var msg map[string]any
		if err := json.Unmarshal(message, &msg); err != nil {
			s.logger.Error("Invalid WebSocket message", slog.Any("error", err))
			continue
		}

		s.handleMessage(connID, msg)
	}
}

// GetConnections returns a snapshot of active connection IDs.
func (s *Server) GetConnections() []string {
	s.connectionsMu.RLock()
	defer s.connectionsMu.RUnlock()
	ids := make([]string, 0, len(s.connections))
	for id := range s.connections {
		ids = append(ids, id)
	}
	return ids
}

// GetSubscribers returns connection IDs subscribed to the given event type.
func (s *Server) GetSubscribers(eventType string) []string {
	s.connectionsMu.RLock()
	defer s.connectionsMu.RUnlock()
	var ids []string
	for id, conn := range s.connections {
		if _, ok := conn.Subscriptions[eventType]; ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// CloseConnection removes and closes a connection by ID.
func (s *Server) CloseConnection(connID string) {
	s.connectionsMu.Lock()
	conn, ok := s.connections[connID]
	if ok {
		delete(s.connections, connID)
	}
	s.connectionsMu.Unlock()
	if ok {
		conn.close()
	}
}

// BroadcastManager returns the server's broadcast manager.
func (s *Server) BroadcastManager() *BroadcastManager {
	return s.broadcastManager
}

// handleMessage processes incoming WebSocket messages
func (s *Server) handleMessage(connID string, msg map[string]any) {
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
func (s *Server) handleSubscribe(connID string, msg map[string]any) {
	subType, ok := msg["event"].(string)
	if !ok || subType == "" {
		return
	}

	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()

	conn, exists := s.connections[connID]
	if !exists {
		return
	}

	conn.Subscriptions[subType] = struct{}{}
	s.logger.Debug("Subscription created", slog.String("conn_id", connID), slog.String("event", subType))
}

// handleUnsubscribe handles unsubscription requests
func (s *Server) handleUnsubscribe(connID string, msg map[string]any) {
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

	if _, ok := conn.Subscriptions[subType]; ok {
		delete(conn.Subscriptions, subType)
		s.logger.Debug("Subscription removed", slog.String("conn_id", connID), slog.String("event", subType))
	}
}

// handleGetTopology handles topology subscription requests
func (s *Server) handleGetTopology(connID string, msg map[string]any) {
	if s.topologySvc == nil {
		return
	}

	clusterID := "default"
	if cid, ok := msg["cluster_id"].(string); ok && cid != "" {
		clusterID = cid
	}

	// Get current topology
	topologyData, err := s.topologySvc.GetTopology(context.Background(), clusterID, "graph", 2)
	if err != nil {
		s.logger.Error("Failed to get topology", slog.Any("error", err))
		return
	}

	payload, err := convertToTopologyResponse(topologyData)
	if err != nil {
		s.logger.Error("Failed to convert topology response", slog.Any("error", err))
		return
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return
	}

	s.broadcastToSubscribers("topology:update", payloadJSON)
}

// broadcastToSubscribers broadcasts a message to all subscribers of an event type.
// It ensures JSON object payloads carry a "type" field matching eventType so native
// WebSocket clients can route events reliably without breaking typed fields.
func (s *Server) broadcastToSubscribers(eventType string, payload []byte) {
	framed := ensureEventType(eventType, payload)

	s.connectionsMu.RLock()
	defer s.connectionsMu.RUnlock()

	for _, conn := range s.connections {
		if _, ok := conn.Subscriptions[eventType]; ok {
			select {
			case conn.send <- framed:
			default:
				s.logger.Warn("WebSocket send buffer full, dropping message", slog.String("event", eventType))
			}
		}
	}
}

func ensureEventType(eventType string, payload []byte) []byte {
	var obj map[string]any
	if err := json.Unmarshal(payload, &obj); err != nil || obj == nil {
		return payload
	}
	if _, exists := obj["type"]; exists {
		return payload
	}
	obj["type"] = eventType
	out, err := json.Marshal(obj)
	if err != nil {
		return payload
	}
	return out
}

// sendPong sends a pong response
func (s *Server) sendPong(connID string) {
	s.connectionsMu.RLock()
	conn, exists := s.connections[connID]
	s.connectionsMu.RUnlock()
	if !exists {
		return
	}

	conn.touch()
	s.sendToConnection(connID, map[string]any{"type": "pong", "status": "pong"})
}

// sendToConnection sends a message to a specific connection
func (s *Server) sendToConnection(connID string, message map[string]any) {
	s.connectionsMu.RLock()
	conn, exists := s.connections[connID]
	s.connectionsMu.RUnlock()
	if !exists {
		return
	}

	data, err := json.Marshal(message)
	if err != nil {
		return
	}
	select {
	case conn.send <- data:
	default:
		s.logger.Warn("WebSocket send buffer full, dropping direct message", slog.String("conn_id", connID))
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
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

// heartbeatLoop sends periodic heartbeats to all connections
func (s *Server) heartbeatLoop(ctx context.Context) {
	interval := time.Duration(s.config.Heartbeat) * time.Second
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.connectionsMu.RLock()
			for _, conn := range s.connections {
				conn.touch()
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
	if s.agentRepo == nil || s.relRepo == nil {
		return
	}
	s.topologySyncer = NewTopologySyncer(
		s.broadcastManager,
		s.agentRepo,
		s.relRepo,
		s.logger,
	)
	go s.topologySyncer.SyncTopology(ctx, "")
	s.logger.Info("topology syncer started")
}

// startIncidentNotifier starts the incident notifier
func (s *Server) startIncidentNotifier(ctx context.Context) {
	s.incidentNotifier = NewIncidentNotifier(
		s.broadcastManager,
		s.incidentRepo,
		s.logger,
	)
	s.incidentNotifier.SubscribeToIncidents(func(msg []byte) {
		s.broadcastToSubscribers("incident:update", msg)
	})
	s.logger.Info("incident notifier started")
}

// startHeartbeatStreamer starts the heartbeat streamer
func (s *Server) startHeartbeatStreamer(ctx context.Context) {
	if s.agentRepo == nil || s.relRepo == nil {
		return
	}
	s.heartbeatStreamer = NewAgentHeartbeatStreamer(
		s.broadcastManager,
		s.agentRepo,
		s.relRepo,
		s.logger,
		5*time.Second,
	)
	go s.heartbeatStreamer.Start(ctx)
	s.logger.Info("heartbeat streamer started")
}

// startReliableDelivery starts the reliable delivery processor
func (s *Server) startReliableDelivery(ctx context.Context) {
	s.reliableDelivery = NewReliableDelivery(
		s.messageQueue,
		s.broadcastManager,
		s.logger,
	)
	go s.reliableDelivery.Start(ctx)
	s.logger.Info("reliable delivery started")
}

// startHealthMonitor starts the connection health monitor
func (s *Server) startHealthMonitor(ctx context.Context) {
	if s.healthMonitor == nil {
		return
	}
	go s.healthMonitor.Start(ctx)
	s.logger.Info("health monitor started")
}
