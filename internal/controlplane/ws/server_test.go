// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func newTestServer() *Server {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewServer(Config{Enabled: true, Host: "127.0.0.1", Port: 0, Heartbeat: 15}, nil, nil, nil, nil, logger)
}

func TestWebSocketServerCreation(t *testing.T) {
	srv := newTestServer()
	if srv == nil {
		t.Fatal("expected non-nil server")
	}
	if srv.BroadcastManager() == nil {
		t.Fatal("expected non-nil broadcast manager")
	}
	if len(srv.GetConnections()) != 0 {
		t.Fatalf("expected 0 connections, got %d", len(srv.GetConnections()))
	}
}

func TestWebSocketSubscribeAndBroadcast(t *testing.T) {
	srv := newTestServer()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.BroadcastManager().Start(ctx)

	ts := httptest.NewServer(http.HandlerFunc(srv.HandleWS))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	// Subscribe to incident updates
	if err := conn.WriteJSON(map[string]any{"type": "subscribe", "event": "incident:update"}); err != nil {
		t.Fatalf("subscribe write failed: %v", err)
	}

	// Wait briefly for subscription to be processed
	deadline := time.Now().Add(2 * time.Second)
	for len(srv.GetSubscribers("incident:update")) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if subs := srv.GetSubscribers("incident:update"); len(subs) != 1 {
		t.Fatalf("expected 1 subscriber, got %d", len(subs))
	}

	// Broadcast an incident event and confirm delivery
	srv.BroadcastManager().BroadcastIncident(ctx, IncidentEvent{
		EventType: "incident:created",
		Data:      map[string]any{"title": "test-alert"},
		Timestamp: time.Now().UTC(),
	})

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("expected broadcast message, got error: %v", err)
	}
	var got struct {
		Type      string `json:"type"`
		EventType string `json:"event_type"`
	}
	if err := json.Unmarshal(msg, &got); err != nil {
		t.Fatalf("failed to decode broadcast: %v", err)
	}
	if got.Type != "incident:update" {
		t.Fatalf("expected type incident:update, got %q", got.Type)
	}
	if got.EventType != "incident:created" {
		t.Fatalf("expected event_type incident:created, got %q", got.EventType)
	}
}

func TestWebSocketPingPong(t *testing.T) {
	srv := newTestServer()
	ts := httptest.NewServer(http.HandlerFunc(srv.HandleWS))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.WriteJSON(map[string]any{"type": "ping"}); err != nil {
		t.Fatalf("ping write failed: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var resp map[string]any
	if err := conn.ReadJSON(&resp); err != nil {
		t.Fatalf("pong read failed: %v", err)
	}
	if resp["type"] != "pong" || resp["status"] != "pong" {
		t.Fatalf("expected type/status pong, got %v", resp)
	}
}

func TestWebSocketCloseConnection(t *testing.T) {
	srv := newTestServer()
	srv.connections["conn-1"] = &Connection{
		ID:            "conn-1",
		Subscriptions: make(map[string]struct{}),
		send:          make(chan []byte, 4),
		done:          make(chan struct{}),
	}
	srv.CloseConnection("conn-1")
	if got := len(srv.GetConnections()); got != 0 {
		t.Fatalf("expected 0 connections after close, got %d", got)
	}
}

func TestConnectionHealthMonitorReport(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mon := NewConnectionHealthMonitor(10*time.Second, logger)
	mon.AddConnection("c1", &Connection{ID: "c1", LastActivity: time.Now()})
	mon.AddConnection("c2", &Connection{ID: "c2", LastActivity: time.Now().Add(-1 * time.Minute)})

	report := mon.GetHealthReport()
	if report["c1"].Health != HealthHealthy {
		t.Fatalf("expected c1 healthy, got %s", report["c1"].Health)
	}
	if report["c2"].Health != HealthUnhealthy {
		t.Fatalf("expected c2 unhealthy, got %s", report["c2"].Health)
	}
}

func TestMessageQueueBounded(t *testing.T) {
	mq := NewMessageQueue(2)
	mq.Enqueue("ev", map[string]any{"i": 1})
	mq.Enqueue("ev", map[string]any{"i": 2})
	mq.Enqueue("ev", map[string]any{"i": 3})

	m1, ok := mq.Dequeue("ev")
	if !ok || m1.Payload["i"] != 2 {
		t.Fatalf("expected oldest retained item i=2, got ok=%v payload=%v", ok, m1.Payload)
	}
	m2, ok := mq.Dequeue("ev")
	if !ok || m2.Payload["i"] != 3 {
		t.Fatalf("expected item i=3, got ok=%v payload=%v", ok, m2.Payload)
	}
	if _, ok := mq.Dequeue("ev"); ok {
		t.Fatal("expected empty queue")
	}
}

func TestWebSocketServerShutdown(t *testing.T) {
	srv := newTestServer()
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("unexpected stop error: %v", err)
	}
}

func TestTicketStore_SingleUseAndExpiry(t *testing.T) {
	store := NewTicketStore()
	ticket, _, err := store.Issue(AuthResult{UserID: "u-1", UserEmail: "a@b.com", Role: "operator"}, time.Minute)
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	got, err := store.Consume(ticket)
	if err != nil {
		t.Fatalf("consume valid ticket: %v", err)
	}
	if got.UserID != "u-1" || got.Role != "operator" {
		t.Fatalf("unexpected ticket result: %+v", got)
	}

	// Second use must fail
	if _, err := store.Consume(ticket); err == nil {
		t.Fatal("expected error when reusing single-use ticket")
	}

	// Expired ticket must fail
	expired, _, err := store.Issue(AuthResult{UserID: "u-2"}, 1*time.Millisecond)
	if err != nil {
		t.Fatalf("issue expired ticket: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := store.Consume(expired); err == nil {
		t.Fatal("expected error for expired ticket")
	}
}

func TestWebSocketOriginAllowlist(t *testing.T) {
	srv := newTestServer()
	srv.SetAllowedOrigins([]string{"https://console.example.com"})

	reqOK := httptest.NewRequest(http.MethodGet, "/ws", nil)
	reqOK.Header.Set("Origin", "https://console.example.com")
	if !srv.checkOrigin(reqOK) {
		t.Fatal("expected configured origin to be allowed")
	}

	reqBad := httptest.NewRequest(http.MethodGet, "/ws", nil)
	reqBad.Header.Set("Origin", "https://evil.example.com")
	if srv.checkOrigin(reqBad) {
		t.Fatal("expected unlisted origin to be rejected")
	}
}

func TestWebSocketTicketAuthUpgrade(t *testing.T) {
	srv := newTestServer()
	srv.SetAuth(NewWebSocketAuth(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))

	ts := httptest.NewServer(http.HandlerFunc(srv.HandleWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	// Unauthenticated upgrade must be rejected
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL, nil); err == nil {
		t.Fatal("expected unauthenticated upgrade to fail")
	} else if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// Upgrade with valid single-use ticket succeeds
	ticket, _, err := srv.TicketStore().Issue(AuthResult{UserID: "u-1", Role: "operator"}, time.Minute)
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL+"?ticket="+ticket, nil)
	if err != nil {
		t.Fatalf("expected upgrade with valid ticket to succeed, got: %v", err)
	}
	_ = conn.Close()

	// Reusing the same ticket must fail
	if _, _, err := websocket.DefaultDialer.Dial(wsURL+"?ticket="+ticket, nil); err == nil {
		t.Fatal("expected upgrade with reused ticket to fail")
	}
}
