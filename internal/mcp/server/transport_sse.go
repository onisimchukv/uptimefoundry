// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/mcp/protocol"
)

// HTTPHandler returns an http.Handler serving SSE (/sse) and JSON-RPC dispatch (/rpc or /message).
func (s *Server) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", s.HandleHTTPRPC)
	mux.HandleFunc("/message", s.HandleHTTPRPC)
	mux.HandleFunc("/sse", s.HandleSSE)
	return s.authMiddleware(mux)
}

// RunHTTP launches an HTTP listener exposing SSE (/sse) and JSON-RPC dispatch (/rpc or /message).
func (s *Server) RunHTTP(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:         addr,
		Handler:      s.HTTPHandler(),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
	}

	go func() {
		<-ctx.Done()
		// WithoutCancel keeps values from ctx while ensuring the shutdown
		// deadline is not cut short by the already-cancelled parent.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	s.logger.Info("mcp server listening over http/sse", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AuthToken == "" {
			// Fail closed: the MCP gateway is mounted on the public control
			// plane mux (bypassing operator JWT), so serving it without an
			// auth token would expose every tool to unauthenticated callers.
			http.Error(w, `{"jsonrpc":"2.0","error":{"code":-32000,"message":"MCP gateway authentication is not configured; set UPTIMEFOUNDRY_MCP_AUTH_TOKEN or security.auth_token"}}`, http.StatusServiceUnavailable)
			return
		}
		authHeader := r.Header.Get("Authorization")
		token := strings.TrimPrefix(authHeader, "Bearer ")
		if len(token) == 0 || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.AuthToken)) != 1 {
			http.Error(w, `{"jsonrpc":"2.0","error":{"code":-32000,"message":"Unauthorized"}}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// HandleHTTPRPC processes inbound JSON-RPC requests over HTTP POST.
func (s *Server) HandleHTTPRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req protocol.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(protocol.Response{
			JSONRPC: "2.0",
			Error:   &protocol.Error{Code: protocol.ErrCodeParse, Message: err.Error()},
		})
		return
	}

	resp := s.HandleRequest(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// HandleSSE handles persistent Server-Sent Events client connections.
func (s *Server) HandleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Emit initial endpoint notification
	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /rpc\n\n")
	flusher.Flush()

	// Keep alive ticker
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
