// SPDX-License-Identifier: Apache-2.0

package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsMiddleware(t *testing.T) {
	collector := NewMetricsCollector()
	collector.SetActiveAgents(5)
	collector.IncrementAgentMessages()

	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	h := collector.MetricsMiddleware(dummyHandler)

	// Issue request to record metrics
	req := httptest.NewRequest(http.MethodGet, "/api/v1/resources", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Query /metrics
	reqMetrics := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	recMetrics := httptest.NewRecorder()
	h.ServeHTTP(recMetrics, reqMetrics)

	if recMetrics.Code != http.StatusOK {
		t.Fatalf("expected 200 from /metrics, got %d", recMetrics.Code)
	}

	body := recMetrics.Body.String()
	if !strings.Contains(body, "uptimefoundry_http_requests_total") {
		t.Errorf("expected http_requests_total in metrics, got: %s", body)
	}
	if !strings.Contains(body, "uptimefoundry_active_agents 5") {
		t.Errorf("expected active_agents 5 in metrics, got: %s", body)
	}
	if !strings.Contains(body, "uptimefoundry_agent_messages_total 1") {
		t.Errorf("expected agent_messages_total 1 in metrics, got: %s", body)
	}
	if !strings.Contains(body, "uptimefoundry_go_goroutines") {
		t.Errorf("expected go_goroutines in metrics, got: %s", body)
	}
}
