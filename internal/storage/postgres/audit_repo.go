// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/core/models"
)

// AuditRepo persists privileged and operational audit events in PostgreSQL.
type AuditRepo struct {
	db *DB
}

// NewAuditRepo constructs an AuditRepo backed by PostgreSQL.
func NewAuditRepo(db *DB) *AuditRepo {
	return &AuditRepo{db: db}
}

// RecordEvent writes a single immutable audit event row to audit_events.
func (r *AuditRepo) RecordEvent(ctx context.Context, event *models.AuditEvent) error {
	if event == nil {
		return fmt.Errorf("audit event is nil")
	}
	detailsJSON, err := json.Marshal(event.Details)
	if err != nil {
		detailsJSON = []byte("{}")
	}
	ts := event.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	const query = `
		INSERT INTO audit_events (actor, action, resource_type, resource_id, outcome, details, timestamp)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`
	if err := r.db.Pool.QueryRow(
		ctx,
		query,
		event.Actor,
		event.Action,
		event.ResourceType,
		event.ResourceID,
		event.Outcome,
		detailsJSON,
		ts,
	).Scan(&event.ID); err != nil {
		return fmt.Errorf("record audit event: %w", err)
	}
	event.Timestamp = ts
	return nil
}
