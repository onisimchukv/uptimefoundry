// SPDX-License-Identifier: Apache-2.0

package http

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	cpws "github.com/onisimchukv/uptimefoundry/internal/controlplane/ws"
)

// TestMetricsMiddlewareAllowsWebSocketUpgrade is a regression test for the
// production bug where statusRecorder (the ResponseWriter wrapper installed by
// MetricsMiddleware) did not implement http.Hijacker, causing gorilla's
// Upgrader to fail with "websocket: response does not implement
// http.Hijacker" and return HTTP 500 for every /ws upgrade.
//
// The test exercises the full production chain: MetricsMiddleware -> mux ->
// ws.Server.HandleWS. Unit tests that call HandleWS directly bypass the
// middleware and therefore never caught this.
func TestMetricsMiddlewareAllowsWebSocketUpgrade(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	wsSrv := cpws.NewServer(cpws.Config{Enabled: true, Host: "127.0.0.1", Port: 0, Heartbeat: 15}, nil, nil, nil, nil, logger)

	metrics := NewMetricsCollector()
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", wsSrv.HandleWS)

	ts := httptest.NewServer(metrics.MetricsMiddleware(mux))
	defer ts.Close()
	defer wsSrv.Stop(context.Background()) //nolint:errcheck // best-effort cleanup

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		if resp != nil {
			t.Fatalf("websocket upgrade through MetricsMiddleware failed: %v (status %d)", err, resp.StatusCode)
		}
		t.Fatalf("websocket upgrade through MetricsMiddleware failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	// Verify the upgraded connection is usable: server must answer a ping.
	if err := conn.WriteJSON(map[string]any{"type": "ping"}); err != nil {
		t.Fatalf("write ping on upgraded connection failed: %v", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	var reply struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&reply); err != nil {
		t.Fatalf("read on upgraded connection failed: %v", err)
	}
	if reply.Type != "pong" {
		t.Fatalf("expected pong reply through middleware-wrapped connection, got %q", reply.Type)
	}
}

// TestStatusRecorderImplementsHijacker pins the interface contract directly so
// the regression cannot silently return.
func TestStatusRecorderImplementsHijacker(t *testing.T) {
	rec := &statusRecorder{
		ResponseWriter: httptest.NewRecorder(),
		statusCode:     http.StatusOK,
	}
	if _, ok := any(rec).(http.Hijacker); !ok {
		t.Fatal("statusRecorder must implement http.Hijacker so protocol upgrades work through MetricsMiddleware")
	}
	if _, ok := any(rec).(http.Flusher); !ok {
		t.Fatal("statusRecorder must implement http.Flusher")
	}
}
