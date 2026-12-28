// SPDX-License-Identifier: Apache-2.0

package ws

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const DefaultTicketTTL = 60 * time.Second

type ticketEntry struct {
	result    AuthResult
	expiresAt time.Time
}

// TicketStore issues and consumes short-lived, single-use WebSocket authentication tickets.
// Browser WebSocket APIs cannot send custom Authorization headers, so clients exchange a JWT
// via POST /api/v1/ws/ticket and present ?ticket=<value> during the WS upgrade handshake.
type TicketStore struct {
	mu      sync.Mutex
	tickets map[string]ticketEntry
}

// NewTicketStore creates an empty TicketStore.
func NewTicketStore() *TicketStore {
	return &TicketStore{
		tickets: make(map[string]ticketEntry),
	}
}

func hashTicket(ticket string) string {
	sum := sha256.Sum256([]byte(ticket))
	return hex.EncodeToString(sum[:])
}

// Issue generates a single-use random ticket bound to the given authenticated user.
func (ts *TicketStore) Issue(result AuthResult, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = DefaultTicketTTL
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	ticket := hex.EncodeToString(raw)
	expiresAt := time.Now().UTC().Add(ttl)
	now := time.Now().UTC()

	ts.mu.Lock()
	for h, entry := range ts.tickets {
		if now.After(entry.expiresAt) {
			delete(ts.tickets, h)
		}
	}
	ts.tickets[hashTicket(ticket)] = ticketEntry{
		result:    result,
		expiresAt: expiresAt,
	}
	ts.mu.Unlock()

	return ticket, expiresAt, nil
}

// Consume atomically validates and deletes a single-use ticket.
func (ts *TicketStore) Consume(ticket string) (*AuthResult, error) {
	if ticket == "" {
		return nil, errors.New("missing websocket ticket")
	}
	h := hashTicket(ticket)

	ts.mu.Lock()
	entry, ok := ts.tickets[h]
	if ok {
		delete(ts.tickets, h)
	}
	ts.mu.Unlock()

	if !ok {
		return nil, errors.New("invalid or already-used websocket ticket")
	}
	if time.Now().UTC().After(entry.expiresAt) {
		return nil, errors.New("websocket ticket expired")
	}
	res := entry.result
	return &res, nil
}
