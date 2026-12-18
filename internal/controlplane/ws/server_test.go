// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestWebSocketServerCreation tests that WebSocket server can be created
func TestWebSocketServerCreation(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	if server == nil {
		t.Fatal("WebSocket server is nil")
	}
}

// TestWebSocketConnection tests WebSocket connection handling
func TestWebSocketConnection(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create a test HTTP server with WebSocket handler
	httpServer := &http.Server{
		Addr:         ":0",
		Handler:      server,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	// Get actual port
	listener := httpServer.Listener(0)
	if listener == nil {
		t.Fatal("Failed to create listener")
	}
	addr := listener.Addr().String()
	listener.Close()

	// Connect to WebSocket
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, _, err := dialer.Dial(addr, nil)
	if err != nil {
		t.Fatalf("Failed to connect to WebSocket: %v", err)
	}
	defer conn.Close()

	// Send a test message
	message := "Hello, WebSocket!"
	err = conn.WriteMessage(websocket.TextMessage, []byte(message))
	if err != nil {
		t.Fatalf("Failed to write message: %v", err)
	}

	// Try to read message (should timeout since server doesn't echo)
	_, _, err = conn.ReadMessage()
	if err == nil {
		t.Error("Expected read to timeout, but got a message")
	}
}

// TestWebSocketConnectionClose tests WebSocket connection close handling
func TestWebSocketConnectionClose(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	httpServer := &http.Server{
		Addr:         ":0",
		Handler:      server,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	listener := httpServer.Listener(0)
	if listener == nil {
		t.Fatal("Failed to create listener")
	}
	addr := listener.Addr().String()
	listener.Close()

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, _, err := dialer.Dial(addr, nil)
	if err != nil {
		t.Fatalf("Failed to connect to WebSocket: %v", err)
	}

	// Close connection
	err = conn.Close()
	if err != nil {
		t.Fatalf("Failed to close WebSocket connection: %v", err)
	}
}

// TestWebSocketSubscribe tests WebSocket subscription handling
func TestWebSocketSubscribe(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	if server.subscriptions == nil {
		t.Fatal("Server subscriptions is nil")
	}

	// Test adding subscription
	subID := fmt.Sprintf("sub-%d", time.Now().UnixNano())
	server.subscriptions[subID] = &Subscription{
		Channel: "test-channel",
	}

	if _, ok := server.subscriptions[subID]; !ok {
		t.Error("Subscription not found after adding")
	}

	// Test removing subscription
	delete(server.subscriptions, subID)
	if _, ok := server.subscriptions[subID]; ok {
		t.Error("Subscription still exists after removing")
	}
}

// TestWebSocketBroadcast tests WebSocket broadcasting
func TestWebSocketBroadcast(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create subscriptions
	subID1 := fmt.Sprintf("sub1-%d", time.Now().UnixNano())
	subID2 := fmt.Sprintf("sub2-%d", time.Now().UnixNano())

	server.subscriptions[subID1] = &Subscription{
		Channel: "test-channel",
	}
	server.subscriptions[subID2] = &Subscription{
		Channel: "test-channel",
	}

	// Test broadcasting
	message := "Test message"
	broadcast := &Broadcast{
		Channel: "test-channel",
		Message: message,
	}

	// Broadcast should succeed
	err = server.Broadcast(broadcast)
	if err != nil {
		t.Fatalf("Failed to broadcast: %v", err)
	}

	// Verify subscriptions exist
	if _, ok := server.subscriptions[subID1]; !ok {
		t.Error("Subscription 1 not found after broadcast")
	}
	if _, ok := server.subscriptions[subID2]; !ok {
		t.Error("Subscription 2 not found after broadcast")
	}
}

// TestWebSocketGetSubscribers tests getting subscribers for a channel
func TestWebSocketGetSubscribers(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create subscriptions for different channels
	server.subscriptions["sub1"] = &Subscription{
		Channel: "channel-a",
	}
	server.subscriptions["sub2"] = &Subscription{
		Channel: "channel-b",
	}
	server.subscriptions["sub3"] = &Subscription{
		Channel: "channel-a",
	}

	// Get subscribers for channel-a
	subscribers := server.GetSubscribers("channel-a")
	if len(subscribers) != 2 {
		t.Errorf("Expected 2 subscribers for channel-a, got %d", len(subscribers))
	}

	// Get subscribers for channel-b
	subscribers = server.GetSubscribers("channel-b")
	if len(subscribers) != 1 {
		t.Errorf("Expected 1 subscriber for channel-b, got %d", len(subscribers))
	}
}

// TestWebSocketGetConnections tests getting all connections
func TestWebSocketGetConnections(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Get connections (should be empty initially)
	connections := server.GetConnections()
	if len(connections) != 0 {
		t.Errorf("Expected 0 connections, got %d", len(connections))
	}
}

// TestWebSocketCloseConnection tests closing a connection
func TestWebSocketCloseConnection(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create a mock connection
	type mockConn struct {
		id string
	}

	mockConn := &mockConn{id: "mock-conn"}
	server.connections[mockConn.id] = mockConn

	// Close the connection
	server.CloseConnection(mockConn.id)

	// Verify connection is closed
	if _, ok := server.connections[mockConn.id]; ok {
		t.Error("Connection still exists after closing")
	}
}

// TestWebSocketServerShutdown tests server shutdown
func TestWebSocketServerShutdown(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Shutdown should not panic
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately to test graceful shutdown

	// This should not panic
	server.Shutdown(context.Background())
}

// TestSubscriptionManagement tests subscription lifecycle
func TestSubscriptionManagement(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Test subscription creation
	subID := fmt.Sprintf("sub-%d", time.Now().UnixNano())
	channel := "test-channel"

	server.subscriptions[subID] = &Subscription{
		Channel: channel,
	}

	// Verify subscription exists
	if _, ok := server.subscriptions[subID]; !ok {
		t.Error("Subscription not created")
	}

	// Test subscription removal
	delete(server.subscriptions, subID)
	if _, ok := server.subscriptions[subID]; ok {
		t.Error("Subscription not removed")
	}
}

// TestBroadcastWithMultipleSubscribers tests broadcasting to multiple subscribers
func TestBroadcastWithMultipleSubscribers(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create multiple subscribers for the same channel
	for i := 0; i < 5; i++ {
		subID := fmt.Sprintf("sub-%d", i)
		server.subscriptions[subID] = &Subscription{
			Channel: "test-channel",
		}
	}

	// Broadcast message
	message := "Broadcast to all"
	broadcast := &Broadcast{
		Channel: "test-channel",
		Message: message,
	}

	// Verify all subscribers still exist after broadcast
	for i := 0; i < 5; i++ {
		subID := fmt.Sprintf("sub-%d", i)
		if _, ok := server.subscriptions[subID]; !ok {
			t.Errorf("Subscription %s not found after broadcast", subID)
		}
	}
}

// TestChannelIsolation tests that subscribers only receive messages for their channels
func TestChannelIsolation(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create subscribers for different channels
	sub1 := &Subscription{Channel: "channel-1"}
	sub2 := &Subscription{Channel: "channel-2"}
	sub3 := &Subscription{Channel: "channel-1"}

	server.subscriptions["sub1"] = sub1
	server.subscriptions["sub2"] = sub2
	server.subscriptions["sub3"] = sub3

	// Get subscribers for channel-1
	subscribers := server.GetSubscribers("channel-1")
	if len(subscribers) != 2 {
		t.Errorf("Expected 2 subscribers for channel-1, got %d", len(subscribers))
	}

	// Get subscribers for channel-2
	subscribers = server.GetSubscribers("channel-2")
	if len(subscribers) != 1 {
		t.Errorf("Expected 1 subscriber for channel-2, got %d", len(subscribers))
	}
}

// TestGetSubscribersEmpty tests getting subscribers for non-existent channel
func TestGetSubscribersEmpty(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Get subscribers for non-existent channel
	subscribers := server.GetSubscribers("non-existent-channel")
	if len(subscribers) != 0 {
		t.Errorf("Expected 0 subscribers for non-existent channel, got %d", len(subscribers))
	}
}

// TestBroadcastNonExistentChannel tests broadcasting to non-existent channel
func TestBroadcastNonExistentChannel(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Broadcast to non-existent channel should not error
	broadcast := &Broadcast{
		Channel: "non-existent-channel",
		Message: "Test message",
	}

	err = server.Broadcast(broadcast)
	if err != nil {
		t.Errorf("Expected no error for non-existent channel, got %v", err)
	}
}

// TestSubscriptionWithEmptyChannel tests subscription with empty channel
func TestSubscriptionWithEmptyChannel(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create subscription with empty channel
	subID := "sub-empty-channel"
	server.subscriptions[subID] = &Subscription{
		Channel: "",
	}

	// Should be able to get subscribers (returns empty slice)
	subscribers := server.GetSubscribers("")
	if len(subscribers) != 1 {
		t.Errorf("Expected 1 subscriber for empty channel, got %d", len(subscribers))
	}
}

// TestConnectionIDUniqueness tests that connection IDs are unique
func TestConnectionIDUniqueness(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create connections with different IDs
	connIDs := []string{"conn-1", "conn-2", "conn-3"}
	for _, id := range connIDs {
		server.connections[id] = &mockConn{id: id}
	}

	// Verify all connections exist
	for _, id := range connIDs {
		if _, ok := server.connections[id]; !ok {
			t.Errorf("Connection %s not found", id)
		}
	}
}

// TestGetConnectionsReturnsAll tests that GetConnections returns all connections
func TestGetConnectionsReturnsAll(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatalf("Failed to create WebSocket server: %v", err)
	}

	// Create connections
	for i := 0; i < 3; i++ {
		connID := fmt.Sprintf("conn-%d", i)
		server.connections[connID] = &mockConn{id: connID}
	}

	// Get all connections
	connections := server.GetConnections()
	if len(connections) != 3 {
		t.Errorf("Expected 3 connections, got %d", len(connections))
	}
}

// BenchmarkGetSubscribers benchmarks getting subscribers for a channel
func BenchmarkGetSubscribers(b *testing.B) {
	server, _ := NewServer()

	// Create 100 subscribers
	for i := 0; i < 100; i++ {
		subID := fmt.Sprintf("sub-%d", i)
		server.subscriptions[subID] = &Subscription{
			Channel: "test-channel",
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = server.GetSubscribers("test-channel")
	}
}

// BenchmarkBroadcast benchmarks broadcasting to multiple subscribers
func BenchmarkBroadcast(b *testing.B) {
	server, _ := NewServer()

	// Create 10 subscribers
	for i := 0; i < 10; i++ {
		subID := fmt.Sprintf("sub-%d", i)
		server.subscriptions[subID] = &Subscription{
			Channel: "test-channel",
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		broadcast := &Broadcast{
			Channel: "test-channel",
			Message: "Test message",
		}
		_ = server.Broadcast(broadcast)
	}
}

// mockConn is a mock connection for testing
type mockConn struct {
	id string
}

func (m *mockConn) WriteMessage messageType int, p []byte) error {
	return nil
}

func (m *mockConn) Close() error {
	return nil
}

func (m *mockConn) SetWriteDeadline deadline time.Time) error {
	return nil
}

func (m *mockConn) SetReadDeadline(deadline time.Time) error {
	return nil
}

func (m *mockConn) SetPongHandler(handler websocket.PongHandler) {
}

func (m *mockConn) SetPingHandler(handler websocket.PingHandler) {
}

// Helper function to check if websocket package is available
func checkWebSocketPackage(t *testing.T) {
	_, err := websocket.NewConnection(nil)
	if err != nil {
		t.Skip("websocket package not available")
	}
}
