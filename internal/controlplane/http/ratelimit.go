// SPDX-License-Identifier: Apache-2.0

package http

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ipRateLimiter is a small per-client token-bucket limiter used to blunt
// brute-force attempts against authentication endpoints. Buckets are keyed by
// client IP (RemoteAddr); expired buckets are garbage-collected lazily.
type ipRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	rate    float64 // tokens added per second
	burst   float64 // maximum bucket size
	now     func() time.Time
}

type tokenBucket struct {
	tokens   float64
	lastSeen time.Time
}

// newIPRateLimiter creates a limiter allowing sustained `rate` requests per
// second per client IP with the given burst capacity.
func newIPRateLimiter(rate float64, burst int) *ipRateLimiter {
	return &ipRateLimiter{
		buckets: make(map[string]*tokenBucket),
		rate:    rate,
		burst:   float64(burst),
		now:     time.Now,
	}
}

// allow reports whether the given client key may perform one request now.
func (l *ipRateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		b = &tokenBucket{tokens: l.burst, lastSeen: now}
		l.buckets[key] = b
	}

	// Refill based on elapsed time.
	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.lastSeen = now
	}

	if b.tokens < 1 {
		return false
	}
	b.tokens--

	// Lazy GC: drop buckets idle for more than an hour when the map grows large.
	if len(l.buckets) > 4096 {
		for k, v := range l.buckets {
			if now.Sub(v.lastSeen) > time.Hour {
				delete(l.buckets, k)
			}
		}
	}
	return true
}

// clientKey extracts a stable key from the request. RemoteAddr includes the
// port, so strip it; X-Forwarded-For is deliberately not trusted because the
// control plane may be exposed directly and the header is client-spoofable.
func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

// Middleware rejects requests that exceed the per-IP rate with HTTP 429.
func (l *ipRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientKey(r)) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"too many requests; slow down"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
