// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/agent/protocol"
)

// HashEnrollmentToken returns the SHA-256 hex digest of a raw bootstrap token.
func HashEnrollmentToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CAStore persists enrollment tokens, enrolled agent fingerprints, issued certificates, and revocations.
type CAStore interface {
	SaveToken(ctx context.Context, tokenHash, envID string, maxUses int, expiresAt time.Time) error
	ConsumeToken(ctx context.Context, tokenHash string, now time.Time) (envID string, err error)
	RegisterEnrolledAgent(ctx context.Context, agentID, hostFingerprint, envID string) error
	GetAgentFingerprint(ctx context.Context, agentID string) (string, bool, error)
	RecordCertificate(ctx context.Context, serial, agentID string, expiresAt time.Time) error
	RevokeCertificate(ctx context.Context, serial string, revokedAt time.Time) error
	IsCertificateRevoked(ctx context.Context, serial string) (bool, error)
}

// TaskStore persists queued operational tasks and active agent heartbeats across restarts.
type TaskStore interface {
	EnqueueTask(ctx context.Context, agentID string, task *protocol.TaskPayload) error
	ClaimNextTask(ctx context.Context, agentID string, now time.Time) (*protocol.TaskPayload, error)
	CompleteTask(ctx context.Context, taskID string, success bool, errMsg string, completedAt time.Time) error
	UpsertActiveAgent(ctx context.Context, agent *ActiveAgent) error
	ListActiveAgents(ctx context.Context) ([]*ActiveAgent, error)
}
