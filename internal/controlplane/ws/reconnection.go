// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"math/rand"
	"reflect"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

// ReconnectionManager handles WebSocket reconnection with exponential backoff
type ReconnectionManager struct {
	maxRetries    int
	initialDelay  time.Duration
	maxDelay      time.Duration
	jitterFactor  float64
	conn          *websocket.Conn
	retryCount    int
	currentDelay  time.Duration
	mu            sync.Mutex
	logger        *slog.Logger
	reconnectChan chan struct{}
}

// NewReconnectionManager creates a new reconnection manager
func NewReconnectionManager(logger *slog.Logger) *ReconnectionManager {
	return &ReconnectionManager{
		maxRetries:    10,
		initialDelay:  1 * time.Second,
		maxDelay:      60 * time.Second,
		jitterFactor:  0.1,
		retryCount:    0,
		currentDelay:  0,
		logger:        logger,
		reconnectChan: make(chan struct{}, 1),
	}
}

// Connect attempts to establish a WebSocket connection
func (rm *ReconnectionManager) Connect(url string) (*websocket.Conn, error) {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, _, err := dialer.Dial(url, nil)
	if err != nil {
		rm.logger.Error("WebSocket connection failed", slog.Any("error", err))
		return nil, err
	}

	rm.conn = conn
	rm.retryCount = 0
	rm.currentDelay = rm.initialDelay

	rm.logger.Info("WebSocket connected", slog.String("url", url))
	return conn, nil
}

// Reconnect attempts to reconnect with exponential backoff
func (rm *ReconnectionManager) Reconnect(url string) bool {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	if rm.retryCount >= rm.maxRetries {
		rm.logger.Error("Max reconnection attempts reached")
		return false
	}

	rm.retryCount++
	rm.currentDelay = rm.calculateBackoff()

	rm.logger.Info("Attempting reconnection",
		slog.Int("retry", rm.retryCount),
		slog.Duration("delay", rm.currentDelay),
	)

	// Schedule reconnection
	go func() {
		time.Sleep(rm.currentDelay)
		rm.attemptConnect(url)
	}()

	return true
}

// calculateBackoff calculates exponential backoff with jitter
func (rm *ReconnectionManager) calculateBackoff() time.Duration {
	exp := float64(rm.initialDelay) * math.Pow(2, float64(rm.retryCount-1))
	capped := math.Min(exp, float64(rm.maxDelay))
	jitter := capped * rm.jitterFactor * rand.Float64() //nolint:gosec // G404: reconnect jitter does not require cryptographic randomness
	return time.Duration(capped - jitter)
}

// attemptConnect attempts to establish a connection
func (rm *ReconnectionManager) attemptConnect(url string) {
	conn, err := rm.Connect(url)
	if err != nil {
		rm.logger.Error("Reconnection failed", slog.Any("error", err))
		rm.Reconnect(url)
		return
	}

	rm.mu.Lock()
	rm.conn = conn
	rm.retryCount = 0
	select {
	case rm.reconnectChan <- struct{}{}:
	default:
	}
	rm.mu.Unlock()
	rm.logger.Info("Reconnection successful")
}

// OnReconnect sets a callback for when reconnection succeeds
func (rm *ReconnectionManager) OnReconnect(callback func()) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	// Store callback (simplified - would need to add field)
}

// ============================================================================
// MESSAGE QUEUING FOR RELIABILITY
// ============================================================================

// MessageQueue queues messages for reliable delivery
type MessageQueue struct {
	channels map[string][]Message
	mu       sync.RWMutex
	maxSize  int
}

// Message represents a queued message
type Message struct {
	Type       string                 `json:"type"`
	Payload    map[string]interface{} `json:"payload"`
	Timestamp  time.Time              `json:"timestamp"`
	RetryCount int                    `json:"retry_count"`
}

// NewMessageQueue creates a new message queue
func NewMessageQueue(maxSize int) *MessageQueue {
	return &MessageQueue{
		channels: make(map[string][]Message),
		maxSize:  maxSize,
	}
}

// Enqueue adds a message to the queue
func (mq *MessageQueue) Enqueue(eventType string, payload map[string]interface{}) {
	mq.mu.Lock()
	defer mq.mu.Unlock()

	message := Message{
		Type:       eventType,
		Payload:    payload,
		Timestamp:  time.Now(),
		RetryCount: 0,
	}

	mq.channels[eventType] = append(mq.channels[eventType], message)

	// Trim if over capacity
	if len(mq.channels[eventType]) > mq.maxSize {
		mq.channels[eventType] = mq.channels[eventType][len(mq.channels[eventType])-mq.maxSize:]
	}
}

// Dequeue removes and returns the next message
func (mq *MessageQueue) Dequeue(eventType string) (Message, bool) {
	mq.mu.Lock()
	defer mq.mu.Unlock()

	messages, ok := mq.channels[eventType]
	if !ok || len(messages) == 0 {
		return Message{}, false
	}

	message := messages[0]
	mq.channels[eventType] = messages[1:]
	return message, true
}

// GetAll returns all queued messages
func (mq *MessageQueue) GetAll() map[string][]Message {
	mq.mu.RLock()
	defer mq.mu.RUnlock()

	result := make(map[string][]Message)
	for k, v := range mq.channels {
		result[k] = v
	}
	return result
}

// ClearMessageQueue clears all queued messages
func (mq *MessageQueue) ClearMessageQueue() {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	mq.channels = make(map[string][]Message)
}

// ============================================================================
// RELIABLE MESSAGE DELIVERY
// ============================================================================

// ReliableDelivery handles reliable message delivery with retry
type ReliableDelivery struct {
	queue      *MessageQueue
	broadcast  *BroadcastManager
	logger     *slog.Logger
	maxRetries int
}

// NewReliableDelivery creates a new reliable delivery handler
func NewReliableDelivery(queue *MessageQueue, broadcast *BroadcastManager, logger *slog.Logger) *ReliableDelivery {
	return &ReliableDelivery{
		queue:      queue,
		broadcast:  broadcast,
		logger:     logger,
		maxRetries: 3,
	}
}

// Start starts the reliable delivery processor
func (rd *ReliableDelivery) Start(ctx context.Context) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rd.processQueue(ctx)
		}
	}
}

// processQueue processes the message queue
func (rd *ReliableDelivery) processQueue(ctx context.Context) {
	rd.queue.mu.Lock()
	snapshot := make(map[string][]Message, len(rd.queue.channels))
	for eventType, messages := range rd.queue.channels {
		cp := make([]Message, len(messages))
		copy(cp, messages)
		snapshot[eventType] = cp
	}
	rd.queue.mu.Unlock()

	for eventType, messages := range snapshot {
		for _, msg := range messages {
			if ctx.Err() != nil {
				return
			}
			if rd.deliverWithRetry(ctx, eventType, msg) {
				rd.queue.mu.Lock()
				rd.queue.channels[eventType] = removeMessage(rd.queue.channels[eventType], msg)
				rd.queue.mu.Unlock()
			}
		}
	}
}

// deliverWithRetry delivers a message with retry logic
func (rd *ReliableDelivery) deliverWithRetry(ctx context.Context, eventType string, msg Message) bool {
	for i := 0; i < rd.maxRetries; i++ {
		if rd.deliverMessage(eventType, msg) {
			return true
		}

		if i < rd.maxRetries-1 {
			time.Sleep(100 * time.Millisecond * time.Duration(i+1))
		}
	}

	rd.logger.Warn("Message delivery failed after max retries",
		slog.String("event_type", eventType),
		slog.Any("payload", msg.Payload),
	)
	return false
}

// deliverMessage delivers a message to subscribers
func (rd *ReliableDelivery) deliverMessage(eventType string, msg Message) bool {
	if rd.broadcast == nil || rd.broadcast.server == nil {
		return false
	}
	payload, _ := json.Marshal(msg)
	rd.broadcast.server.broadcastToSubscribers(eventType, payload)
	return true
}

// removeMessage removes a message from a slice
func removeMessage(slice []Message, msg Message) []Message {
	for i, m := range slice {
		if m.Type == msg.Type && reflect.DeepEqual(m.Payload, msg.Payload) {
			return append(slice[:i], slice[i+1:]...)
		}
	}
	return slice
}

// ============================================================================
// CONNECTION HEALTH MONITORING
// ============================================================================

// ConnectionHealthMonitor monitors WebSocket connection health
type ConnectionHealthMonitor struct {
	connections map[string]*Connection
	healthChan  chan ConnectionHealth
	mu          sync.RWMutex
	threshold   time.Duration
	logger      *slog.Logger
}

// ConnectionHealth represents the health status of a connection
type ConnectionHealth struct {
	ConnectionID string
	LastActivity time.Time
	Health       ConnectionHealthStatus
	Reason       string
	Timestamp    time.Time
}

// ConnectionHealthStatus represents the health status
type ConnectionHealthStatus string

const (
	HealthHealthy   ConnectionHealthStatus = "healthy"
	HealthWarning   ConnectionHealthStatus = "warning"
	HealthUnhealthy ConnectionHealthStatus = "unhealthy"
	HealthUnknown   ConnectionHealthStatus = "unknown"
)

// NewConnectionHealthMonitor creates a new health monitor
func NewConnectionHealthMonitor(threshold time.Duration, logger *slog.Logger) *ConnectionHealthMonitor {
	return &ConnectionHealthMonitor{
		connections: make(map[string]*Connection),
		healthChan:  make(chan ConnectionHealth, 100),
		threshold:   threshold,
		logger:      logger,
	}
}

// AddConnection adds a connection to monitor
func (cm *ConnectionHealthMonitor) AddConnection(connID string, conn *Connection) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.connections[connID] = conn
}

// RemoveConnection removes a connection from monitoring
func (cm *ConnectionHealthMonitor) RemoveConnection(connID string) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	delete(cm.connections, connID)
}

// UpdateHealth updates the health status of a connection
func (cm *ConnectionHealthMonitor) UpdateHealth(connID string) ConnectionHealth {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	conn, exists := cm.connections[connID]
	if !exists {
		return ConnectionHealth{
			ConnectionID: connID,
			Health:       HealthUnknown,
			Reason:       "connection not found",
		}
	}

	health := cm.evaluateHealth(conn)
	select {
	case cm.healthChan <- health:
	default:
	}
	return health
}

// evaluateHealth evaluates the health status of a connection
func (cm *ConnectionHealthMonitor) evaluateHealth(conn *Connection) ConnectionHealth {
	now := time.Now()
	conn.mu.RLock()
	lastActivity := conn.LastActivity
	conn.mu.RUnlock()
	idleTime := now.Sub(lastActivity)

	var health ConnectionHealthStatus
	var reason string

	switch {
	case idleTime > cm.threshold*3:
		health = HealthUnhealthy
		reason = "connection idle for too long"
	case idleTime > cm.threshold:
		health = HealthWarning
		reason = "connection idle"
	default:
		health = HealthHealthy
		reason = "active"
	}

	return ConnectionHealth{
		ConnectionID: conn.ID,
		LastActivity: lastActivity,
		Health:       health,
		Reason:       reason,
		Timestamp:    now,
	}
}

// Start periodically evaluates health for all tracked connections until ctx is canceled.
func (cm *ConnectionHealthMonitor) Start(ctx context.Context) {
	interval := cm.threshold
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
			cm.GetHealthReport()
		}
	}
}

// GetHealthReport generates a health report for all connections
func (cm *ConnectionHealthMonitor) GetHealthReport() map[string]ConnectionHealth {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	report := make(map[string]ConnectionHealth, len(cm.connections))
	for connID, conn := range cm.connections {
		report[connID] = cm.evaluateHealth(conn)
	}
	return report
}

// ============================================================================
// WEBSOCKET AUTHENTICATION
// ============================================================================

// WebSocketAuth handles WebSocket authentication
type WebSocketAuth struct {
	jwtManager *auth.JWTManager
	userRepo   ports.UserRepository
	logger     *slog.Logger
}

// NewWebSocketAuth creates a new WebSocket auth handler
func NewWebSocketAuth(jwtManager *auth.JWTManager, userRepo ports.UserRepository, logger *slog.Logger) *WebSocketAuth {
	return &WebSocketAuth{
		jwtManager: jwtManager,
		userRepo:   userRepo,
		logger:     logger,
	}
}

// Authenticate authenticates a WebSocket connection
func (wsa *WebSocketAuth) Authenticate(headers map[string]string) (*AuthResult, error) {
	if wsa.jwtManager == nil || wsa.userRepo == nil {
		return nil, errors.New("websocket authentication not configured")
	}
	authHeader := headers["Authorization"]
	if authHeader == "" {
		return nil, errors.New("missing authorization header")
	}

	token, err := auth.ExtractTokenFromRequest(authHeader)
	if err != nil {
		return nil, err
	}

	claims, err := wsa.jwtManager.ValidateToken(token)
	if err != nil {
		return nil, err
	}

	// Verify user exists
	user, err := wsa.userRepo.GetUserByID(context.Background(), claims.UserID)
	if err != nil {
		return nil, err
	}

	if !user.Enabled {
		return nil, errors.New("user account disabled")
	}

	return &AuthResult{
		UserID:    claims.UserID,
		UserEmail: user.Email,
		Role:      string(user.Role),
	}, nil
}

// AuthResult represents authentication result
type AuthResult struct {
	UserID    string
	UserEmail string
	Role      string
}
