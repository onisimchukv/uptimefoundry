// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/onisimchukv/uptimefoundry/internal/agent/protocol"
	cpagent "github.com/onisimchukv/uptimefoundry/internal/controlplane/agent"
)

// ControlPlaneStore persists CA enrollment state, revocations, active agents, and queued tasks in PostgreSQL.
type ControlPlaneStore struct {
	db *DB
}

// NewControlPlaneStore constructs a PostgreSQL-backed CA and task store.
func NewControlPlaneStore(db *DB) *ControlPlaneStore {
	return &ControlPlaneStore{db: db}
}

// SaveToken stores a hashed bootstrap token in enrollment_tokens.
func (s *ControlPlaneStore) SaveToken(ctx context.Context, tokenHash, envID string, maxUses int, expiresAt time.Time) error {
	const q = `
		INSERT INTO enrollment_tokens (token_hash, environment_id, max_uses, used_count, expires_at)
		VALUES ($1, $2, $3, 0, $4)
		ON CONFLICT (token_hash) DO NOTHING
	`
	_, err := s.db.Pool.Exec(ctx, q, tokenHash, envID, maxUses, expiresAt)
	if err != nil {
		return fmt.Errorf("save enrollment token: %w", err)
	}
	return nil
}

// ConsumeToken atomically validates and increments used_count for a bootstrap token.
func (s *ControlPlaneStore) ConsumeToken(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	const q = `
		UPDATE enrollment_tokens
		SET used_count = used_count + 1
		WHERE token_hash = $1
		  AND expires_at > $2
		  AND (max_uses <= 0 OR used_count < max_uses)
		RETURNING environment_id
	`
	var envID string
	err := s.db.Pool.QueryRow(ctx, q, tokenHash, now).Scan(&envID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", errors.New("invalid, expired, or exhausted enrollment token")
		}
		return "", fmt.Errorf("consume enrollment token: %w", err)
	}
	return envID, nil
}

// RegisterEnrolledAgent persists an enrolled agent ID and host fingerprint for clone detection.
func (s *ControlPlaneStore) RegisterEnrolledAgent(ctx context.Context, agentID, hostFingerprint, envID string) error {
	const q = `
		INSERT INTO enrolled_agents (agent_id, host_fingerprint, environment_id, health_status)
		VALUES ($1, $2, $3, 'enrolled')
		ON CONFLICT (agent_id) DO UPDATE
		SET host_fingerprint = EXCLUDED.host_fingerprint,
		    environment_id = CASE WHEN EXCLUDED.environment_id <> '' THEN EXCLUDED.environment_id ELSE enrolled_agents.environment_id END
	`
	_, err := s.db.Pool.Exec(ctx, q, agentID, hostFingerprint, envID)
	if err != nil {
		return fmt.Errorf("register enrolled agent: %w", err)
	}
	return nil
}

// GetAgentFingerprint looks up the stored host fingerprint for clone detection.
func (s *ControlPlaneStore) GetAgentFingerprint(ctx context.Context, agentID string) (string, bool, error) {
	const q = `SELECT host_fingerprint FROM enrolled_agents WHERE agent_id = $1`
	var fp string
	err := s.db.Pool.QueryRow(ctx, q, agentID).Scan(&fp)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("get agent fingerprint: %w", err)
	}
	return fp, true, nil
}

// RecordCertificate stores metadata for an issued agent client certificate.
func (s *ControlPlaneStore) RecordCertificate(ctx context.Context, serial, agentID string, expiresAt time.Time) error {
	const q = `
		INSERT INTO agent_certificates (serial, agent_id, expires_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (serial) DO NOTHING
	`
	_, err := s.db.Pool.Exec(ctx, q, serial, agentID, expiresAt)
	if err != nil {
		return fmt.Errorf("record agent certificate: %w", err)
	}
	return nil
}

// RevokeCertificate marks a certificate serial as revoked (persistent CRL).
func (s *ControlPlaneStore) RevokeCertificate(ctx context.Context, serial string, revokedAt time.Time) error {
	const q = `UPDATE agent_certificates SET revoked_at = $2 WHERE serial = $1 AND revoked_at IS NULL`
	_, err := s.db.Pool.Exec(ctx, q, serial, revokedAt)
	if err != nil {
		return fmt.Errorf("revoke agent certificate: %w", err)
	}
	return nil
}

// IsCertificateRevoked returns true if the certificate serial has been revoked.
func (s *ControlPlaneStore) IsCertificateRevoked(ctx context.Context, serial string) (bool, error) {
	const q = `SELECT revoked_at IS NOT NULL FROM agent_certificates WHERE serial = $1`
	var revoked bool
	err := s.db.Pool.QueryRow(ctx, q, serial).Scan(&revoked)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("check certificate revocation: %w", err)
	}
	return revoked, nil
}

// EnqueueTask persists a signed operational task for delivery to agentID.
func (s *ControlPlaneStore) EnqueueTask(ctx context.Context, agentID string, task *protocol.TaskPayload) error {
	if task == nil {
		return nil
	}
	paramsJSON, _ := json.Marshal(task.Parameters)
	const q = `
		INSERT INTO agent_tasks (
			task_id, agent_id, task_type, target, parameters, approved_by, issued_at, expires_at, dry_run, signature, status
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'pending'
		)
		ON CONFLICT (task_id) DO NOTHING
	`
	_, err := s.db.Pool.Exec(ctx, q,
		task.TaskID,
		agentID,
		task.TaskType,
		task.Target,
		paramsJSON,
		task.ApprovedBy,
		task.IssuedAt,
		task.ExpiresAt,
		task.DryRun,
		task.Signature,
	)
	if err != nil {
		return fmt.Errorf("enqueue agent task: %w", err)
	}
	return nil
}

// ClaimNextTask atomically leases the oldest unexpired pending task for agentID.
func (s *ControlPlaneStore) ClaimNextTask(ctx context.Context, agentID string, now time.Time) (*protocol.TaskPayload, error) {
	const q = `
		WITH next_task AS (
			SELECT task_id
			FROM agent_tasks
			WHERE agent_id = $1
			  AND status = 'pending'
			  AND expires_at > $2
			ORDER BY created_at ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE agent_tasks t
		SET status = 'leased', leased_at = $2, attempts = t.attempts + 1
		FROM next_task
		WHERE t.task_id = next_task.task_id
		RETURNING t.task_id, t.task_type, t.target, t.parameters, t.approved_by, t.issued_at, t.expires_at, t.dry_run, t.signature
	`
	var task protocol.TaskPayload
	var paramsRaw []byte
	err := s.db.Pool.QueryRow(ctx, q, agentID, now).Scan(
		&task.TaskID,
		&task.TaskType,
		&task.Target,
		&paramsRaw,
		&task.ApprovedBy,
		&task.IssuedAt,
		&task.ExpiresAt,
		&task.DryRun,
		&task.Signature,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("claim next agent task: %w", err)
	}
	if len(paramsRaw) > 0 {
		_ = json.Unmarshal(paramsRaw, &task.Parameters)
	}
	return &task, nil
}

// CompleteTask records completion or failure of a leased task.
func (s *ControlPlaneStore) CompleteTask(ctx context.Context, taskID string, success bool, errMsg string, completedAt time.Time) error {
	status := "completed"
	if !success {
		status = "failed"
	}
	const q = `
		UPDATE agent_tasks
		SET status = $2, error_message = $3, completed_at = $4
		WHERE task_id = $1
	`
	_, err := s.db.Pool.Exec(ctx, q, taskID, status, errMsg, completedAt)
	if err != nil {
		return fmt.Errorf("complete agent task: %w", err)
	}
	return nil
}

// UpsertActiveAgent persists latest registration/heartbeat state for an agent.
func (s *ControlPlaneStore) UpsertActiveAgent(ctx context.Context, agent *cpagent.ActiveAgent) error {
	if agent == nil {
		return nil
	}
	capsJSON, _ := json.Marshal(agent.Capabilities)
	dropsJSON, _ := json.Marshal(agent.DropCounters)
	const q = `
		INSERT INTO enrolled_agents (
			agent_id, host_fingerprint, last_seen_at, tier, health_status, capabilities, drop_counters, wal_bytes, shed_level
		) VALUES (
			$1, '', $2, $3, $4, $5, $6, $7, $8
		)
		ON CONFLICT (agent_id) DO UPDATE
		SET last_seen_at = EXCLUDED.last_seen_at,
		    tier = EXCLUDED.tier,
		    health_status = EXCLUDED.health_status,
		    capabilities = CASE WHEN EXCLUDED.capabilities <> '{}'::jsonb THEN EXCLUDED.capabilities ELSE enrolled_agents.capabilities END,
		    drop_counters = EXCLUDED.drop_counters,
		    wal_bytes = EXCLUDED.wal_bytes,
		    shed_level = EXCLUDED.shed_level
	`
	_, err := s.db.Pool.Exec(ctx, q,
		agent.AgentID,
		agent.LastSeen,
		agent.Tier,
		agent.HealthStatus,
		capsJSON,
		dropsJSON,
		agent.WALBytes,
		agent.ShedLevel,
	)
	if err != nil {
		return fmt.Errorf("upsert active agent: %w", err)
	}
	return nil
}

// ListActiveAgents returns persisted active agent states.
func (s *ControlPlaneStore) ListActiveAgents(ctx context.Context) ([]*cpagent.ActiveAgent, error) {
	const q = `
		SELECT agent_id, last_seen_at, tier, health_status, capabilities, drop_counters, wal_bytes, shed_level
		FROM enrolled_agents
		ORDER BY last_seen_at DESC NULLS LAST
	`
	rows, err := s.db.Pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list active agents: %w", err)
	}
	defer rows.Close()

	var list []*cpagent.ActiveAgent
	for rows.Next() {
		var a cpagent.ActiveAgent
		var lastSeen *time.Time
		var capsRaw, dropsRaw []byte
		if err := rows.Scan(&a.AgentID, &lastSeen, &a.Tier, &a.HealthStatus, &capsRaw, &dropsRaw, &a.WALBytes, &a.ShedLevel); err != nil {
			return nil, err
		}
		if lastSeen != nil {
			a.LastSeen = *lastSeen
		}
		if len(capsRaw) > 0 {
			_ = json.Unmarshal(capsRaw, &a.Capabilities)
		}
		if len(dropsRaw) > 0 {
			_ = json.Unmarshal(dropsRaw, &a.DropCounters)
		}
		list = append(list, &a)
	}
	return list, rows.Err()
}
