// SPDX-License-Identifier: Apache-2.0

package http

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/onisimchukv/uptimefoundry/internal/controlplane/ws"
)

// WebSocketHandler handles WebSocket connections
type WebSocketHandler struct {
	server *ws.Server
	logger *slog.Logger
}

// NewWebSocketHandler creates a new WebSocket handler
func NewWebSocketHandler(server *ws.Server, logger *slog.Logger) *WebSocketHandler {
	return &WebSocketHandler{
		server: server,
		logger: logger,
	}
}

// HandleWS handles WebSocket connections
func (h *WebSocketHandler) HandleWS(w http.ResponseWriter, r *http.Request) {
	h.server.handleWS(w, r)
}
