// SPDX-License-Identifier: Apache-2.0

package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIPRateLimiterAllowsBurstThenRejects(t *testing.T) {
	base := time.Unix(0, 0)
	l := newIPRateLimiter(0.2, 3) // burst of 3, 1 token per 5s
	current := base
	l.now = func() time.Time { return current }

	handler := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth", nil)
		r.RemoteAddr = "203.0.113.9:1234"
		return r
	}

	// Burst of 3 allowed.
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req())
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i+1, rec.Code)
		}
	}

	// 4th immediate request rejected.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req())
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after burst, got %d", rec.Code)
	}

	// Different IP has its own bucket.
	other := httptest.NewRequest(http.MethodPost, "/api/v1/users/auth", nil)
	other.RemoteAddr = "203.0.113.10:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, other)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected independent bucket per IP, got %d", rec.Code)
	}

	// After enough elapsed time a token refills.
	current = current.Add(6 * time.Second)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req())
	if rec.Code != http.StatusOK {
		t.Fatalf("expected refill after elapsed time, got %d", rec.Code)
	}
}

func TestClientKeyStripsPort(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "198.51.100.7:54321"
	if key := clientKey(r); key != "198.51.100.7" {
		t.Fatalf("expected port-stripped key, got %q", key)
	}
}
