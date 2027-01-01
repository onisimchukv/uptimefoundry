// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"io"
	"path/filepath"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/agent/identity"
	"github.com/onisimchukv/uptimefoundry/internal/agent/protocol"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
)

func TestCAEnrollmentAndCloneDetection(t *testing.T) {
	ca, err := NewCA()
	if err != nil {
		t.Fatalf("failed to create ca: %v", err)
	}

	token := ca.CreateBootstrapToken("env-prod-1", 1, 1*time.Hour)

	// Generate client key and CSR
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to gen key: %v", err)
	}

	csrPEM, err := identity.CreateCSR(clientKey, "pending-agent")
	if err != nil {
		t.Fatalf("failed to create csr: %v", err)
	}

	// 1. Successful Enrollment
	fingerprint1 := "fp-machine-original-12345"
	agentID, certPEM, expiresAt, err := ca.Enroll(token, fingerprint1, csrPEM)
	if err != nil {
		t.Fatalf("enrollment failed: %v", err)
	}

	if agentID == "" || len(certPEM) == 0 {
		t.Fatal("expected non-empty agentID and certPEM")
	}
	if time.Until(expiresAt) <= 0 {
		t.Fatal("expected cert to expire in the future")
	}

	// 2. Second enrollment with same single-use token must be refused
	_, _, _, err = ca.Enroll(token, "fp-machine-clone", csrPEM)
	if err == nil {
		t.Fatal("expected single-use token reuse to be rejected")
	}

	// 3. Clone Detection on Renewal
	newCSRPEM, _ := identity.CreateCSR(clientKey, agentID)
	// Same fingerprint -> Success
	_, _, err = ca.RenewCertificate(agentID, fingerprint1, newCSRPEM)
	if err != nil {
		t.Fatalf("renewal with matching fingerprint should succeed: %v", err)
	}

	// Different fingerprint -> Clone Detected!
	_, _, err = ca.RenewCertificate(agentID, "fp-machine-cloned-bad-actor", newCSRPEM)
	if err == nil {
		t.Fatal("expected clone with mismatched fingerprint to be rejected")
	}
}

// enrollTestAgent bootstrap-enrolls an agent with the CA and returns its ID
// and host fingerprint. All agent message classes require enrollment.
func enrollTestAgent(t *testing.T, ca *CA, fingerprint string) (agentID string) {
	t.Helper()
	token := ca.CreateBootstrapToken("env-test", 1, time.Hour)
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to gen test key: %v", err)
	}
	csrPEM, err := identity.CreateCSR(clientKey, "pending-agent")
	if err != nil {
		t.Fatalf("failed to create test csr: %v", err)
	}
	id, _, _, err := ca.Enroll(token, fingerprint, csrPEM)
	if err != nil {
		t.Fatalf("test enrollment failed: %v", err)
	}
	return id
}

type mockResourceRepo struct {
	upsertedRes []*models.Resource
	upsertedRel []*models.Relationship
}

func (m *mockResourceRepo) UpsertResource(ctx context.Context, res *models.Resource) error {
	m.upsertedRes = append(m.upsertedRes, res)
	return nil
}
func (m *mockResourceRepo) GetResourceByID(ctx context.Context, id string) (*models.Resource, error) {
	return nil, nil
}
func (m *mockResourceRepo) ListResources(ctx context.Context, envID string, kind models.ResourceKind, limit, offset int) ([]*models.Resource, error) {
	return m.upsertedRes, nil
}
func (m *mockResourceRepo) UpsertRelationship(ctx context.Context, rel *models.Relationship) error {
	m.upsertedRel = append(m.upsertedRel, rel)
	return nil
}
func (m *mockResourceRepo) GetRelationships(ctx context.Context, resourceID string) ([]*models.Relationship, error) {
	return m.upsertedRel, nil
}
func (m *mockResourceRepo) GetTopologySubgraph(ctx context.Context, rootResourceID string, hops int) ([]*models.Resource, []*models.Relationship, error) {
	return nil, nil, nil
}
func (m *mockResourceRepo) ExecuteCypher(ctx context.Context, query string) (any, error) {
	return nil, nil
}

func TestIngestionService(t *testing.T) {
	ca, _ := NewCA()
	mockRepo := &mockResourceRepo{}
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	svc := NewIngestionService(ca, mockRepo, logger)

	agentID := enrollTestAgent(t, ca, "fp-test")

	// 1. Test Register
	regMsg := &protocol.AgentMessage{
		AgentID:     agentID,
		Class:       protocol.ClassRegister,
		Sequence:    1,
		Register: &protocol.RegisterPayload{
			AgentVersion:    "1.3.0",
			HostFingerprint: "fp-test",
			Capabilities:    map[string]any{"tier": 1},
		},
	}
	resp, err := svc.HandleMessage(context.Background(), regMsg)
	if err != nil {
		t.Fatalf("unexpected register error: %v", err)
	}
	if resp.Policy == nil {
		t.Fatal("expected server policy returned on register")
	}

	// 2. Test Inventory Delta
	invMsg := &protocol.AgentMessage{
		AgentID:  agentID,
		Class:    protocol.ClassInventory,
		Sequence: 2,
		Inventory: &protocol.InventoryDeltaPayload{
			UpsertedResources: []*models.Resource{
				{ID: "res-host-1", Kind: models.KindHost, Name: "worker-01"},
			},
			Relationships: []*models.Relationship{
				{SourceResourceID: "res-host-1", TargetResourceID: "res-net-1", RelationshipType: models.RelContains},
			},
		},
	}
	respInv, err := svc.HandleMessage(context.Background(), invMsg)
	if err != nil {
		t.Fatalf("unexpected inventory error: %v", err)
	}
	if respInv.AckSequence != 2 {
		t.Fatalf("expected ack sequence 2, got %d", respInv.AckSequence)
	}
	if len(mockRepo.upsertedRes) != 1 {
		t.Fatalf("expected 1 resource persisted in repo, got %d", len(mockRepo.upsertedRes))
	}
	if len(mockRepo.upsertedRel) != 1 {
		t.Fatalf("expected 1 relationship persisted in repo, got %d", len(mockRepo.upsertedRel))
	}

	// 3. Test Flow Delta
	flowMsg := &protocol.AgentMessage{
		AgentID:  agentID,
		Class:    protocol.ClassFlow,
		Sequence: 3,
		Flow: &protocol.FlowDeltaPayload{
			Edges: []protocol.FlowEdge{
				{
					SourceWorkload: "pod-billing",
					DestWorkload:   "db-postgres",
					Protocol:       "postgres",
					MeanRTTMs:      1.45,
					BytesSent:      1024,
					BytesRecv:      4096,
				},
			},
		},
	}
	respFlow, err := svc.HandleMessage(context.Background(), flowMsg)
	if err != nil {
		t.Fatalf("unexpected flow error: %v", err)
	}
	if respFlow.AckSequence != 3 {
		t.Fatalf("expected ack sequence 3, got %d", respFlow.AckSequence)
	}
	if len(mockRepo.upsertedRel) != 2 {
		t.Fatalf("expected flow edge persisted as relationship, got total %d", len(mockRepo.upsertedRel))
	}
	lastRel := mockRepo.upsertedRel[1]
	if lastRel.RelationshipType != models.RelConnectsTo {
		t.Fatalf("expected relationship CONNECTS_TO, got %s", lastRel.RelationshipType)
	}
	if lastRel.Weight != 1.45 {
		t.Fatalf("expected weight 1.45 ms, got %f", lastRel.Weight)
	}
}

type testMockRemediationRepo struct {
	recordedID     string
	recordedResult map[string]any
	recordedErr    error
}

func (m *testMockRemediationRepo) CreateProposal(ctx context.Context, rem *models.Remediation) error {
	return nil
}

func (m *testMockRemediationRepo) GetProposalByID(ctx context.Context, id string) (*models.Remediation, error) {
	return nil, nil
}

func (m *testMockRemediationRepo) ApproveProposal(ctx context.Context, id, approver string) error {
	return nil
}

func (m *testMockRemediationRepo) RecordExecution(ctx context.Context, id string, result map[string]any, execErr error) error {
	m.recordedID = id
	m.recordedResult = result
	m.recordedErr = execErr
	return nil
}

func TestIngestionService_TaskDispatchAndExecution(t *testing.T) {
	ca, _ := NewCA()
	mockRepo := &mockResourceRepo{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	svc := NewIngestionService(ca, mockRepo, logger)
	remRepo := &testMockRemediationRepo{}
	svc.SetRemediationRepo(remRepo)

	agentID := enrollTestAgent(t, ca, "fp-task-agent")

	// 1. Queue a task for the enrolled agent
	task := &protocol.TaskPayload{
		TaskID:     "rem-100",
		TaskType:   "systemd_restart",
		Target:     "nginx.service",
		ApprovedBy: "alice",
		Signature:  "test-sig-123",
	}
	target := svc.QueueTask(agentID, task)
	if target != agentID {
		t.Fatalf("expected target %s, got %s", agentID, target)
	}

	// 2. Agent sends heartbeat -> receives the queued task
	hbMsg := &protocol.AgentMessage{
		AgentID:   agentID,
		Class:     protocol.ClassHeartbeat,
		Sequence:  10,
		Heartbeat: &protocol.HeartbeatPayload{HealthStatus: "healthy"},
	}
	resp, err := svc.HandleMessage(context.Background(), hbMsg)
	if err != nil {
		t.Fatalf("unexpected heartbeat error: %v", err)
	}
	if resp.Task == nil {
		t.Fatal("expected pending task to be dispatched in server response")
	}
	if resp.Task.TaskID != "rem-100" || resp.Task.TaskType != "systemd_restart" {
		t.Fatalf("unexpected task in response: %+v", resp.Task)
	}

	// 3. Second heartbeat -> queue is empty, no task returned
	resp2, _ := svc.HandleMessage(context.Background(), hbMsg)
	if resp2.Task != nil {
		t.Fatal("expected no task in second response since task queue was drained")
	}

	// 4. Agent sends task execution result
	taskResMsg := &protocol.AgentMessage{
		AgentID:  agentID,
		Class:    protocol.ClassTask,
		Sequence: 11,
		TaskResult: &protocol.TaskResultPayload{
			TaskID:       "rem-100",
			Success:      true,
			Status:       "success",
			Output:       "nginx.service successfully restarted",
			DurationMs:   120,
			CompletedAt:  time.Now().UTC(),
		},
	}
	_, err = svc.HandleMessage(context.Background(), taskResMsg)
	if err != nil {
		t.Fatalf("unexpected task result error: %v", err)
	}

	// Verify remediation repo recorded the execution
	if remRepo.recordedID != "rem-100" {
		t.Fatalf("expected recorded task ID 'rem-100', got %q", remRepo.recordedID)
	}
	if remRepo.recordedResult["output"] != "nginx.service successfully restarted" {
		t.Fatalf("expected recorded output to match, got %+v", remRepo.recordedResult)
	}
	if remRepo.recordedErr != nil {
		t.Fatalf("expected nil recorded error for successful task, got %v", remRepo.recordedErr)
	}
}

func TestIngestionServiceRejectsUnenrolledAgents(t *testing.T) {
	ca, _ := NewCA()
	mockRepo := &mockResourceRepo{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewIngestionService(ca, mockRepo, logger)

	// Message from an agent ID that never enrolled must be rejected.
	_, err := svc.HandleMessage(context.Background(), &protocol.AgentMessage{
		AgentID:  "attacker-controlled-id",
		Class:    protocol.ClassHeartbeat,
		Sequence: 1,
	})
	if !errors.Is(err, ErrUnenrolledAgent) {
		t.Fatalf("expected ErrUnenrolledAgent, got %v", err)
	}

	// Message without an agent ID must be rejected.
	_, err = svc.HandleMessage(context.Background(), &protocol.AgentMessage{
		Class: protocol.ClassHeartbeat,
	})
	if !errors.Is(err, ErrMissingAgentID) {
		t.Fatalf("expected ErrMissingAgentID, got %v", err)
	}

	// cert_renew for an unknown agent must not mint a certificate.
	clientKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csrPEM, _ := identity.CreateCSR(clientKey, "attacker-controlled-id")
	_, err = svc.HandleMessage(context.Background(), &protocol.AgentMessage{
		AgentID: "attacker-controlled-id",
		Class:   protocol.ClassCertRenew,
		CertRenew: &protocol.CertRenewRequest{
			HostFingerprint: "",
			CSR:             csrPEM,
		},
	})
	if err == nil {
		t.Fatal("expected cert renewal for unenrolled agent to be rejected")
	}
}

func TestCARenewalFailsClosed(t *testing.T) {
	ca, _ := NewCA()

	// Enrollment without a host fingerprint must be rejected.
	token := ca.CreateBootstrapToken("env-test", 1, time.Hour)
	clientKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csrPEM, _ := identity.CreateCSR(clientKey, "pending-agent")
	if _, _, _, err := ca.Enroll(token, "", csrPEM); err == nil {
		t.Fatal("expected enrollment without host fingerprint to be rejected")
	}

	agentID := enrollTestAgent(t, ca, "fp-renew-ok")
	newCSR, _ := identity.CreateCSR(clientKey, agentID)

	// Empty fingerprint on renewal must be rejected (was the impersonation bypass).
	if _, _, err := ca.RenewCertificate(agentID, "", newCSR); err == nil {
		t.Fatal("expected renewal with empty fingerprint to be rejected")
	}

	// Unknown agent must be rejected even if it presents a fingerprint.
	if _, _, err := ca.RenewCertificate("unknown-agent", "whatever", newCSR); err == nil {
		t.Fatal("expected renewal for unenrolled agent to be rejected")
	}

	// Legit renewal still works.
	if _, _, err := ca.RenewCertificate(agentID, "fp-renew-ok", newCSR); err != nil {
		t.Fatalf("legit renewal should succeed: %v", err)
	}
}

func TestCAPersistenceAndRevocation(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")

	ca1, err := LoadOrCreateCA(certPath, keyPath)
	if err != nil {
		t.Fatalf("create persisted ca: %v", err)
	}
	ca2, err := LoadOrCreateCA(certPath, keyPath)
	if err != nil {
		t.Fatalf("reload persisted ca: %v", err)
	}
	if string(ca1.CACertificatePEM()) != string(ca2.CACertificatePEM()) {
		t.Fatal("reloaded CA certificate does not match original")
	}

	if err := ca2.RevokeCertificate(context.Background(), "serial-123"); err != nil {
		t.Fatalf("revoke certificate: %v", err)
	}
	revoked, err := ca2.IsCertificateRevoked(context.Background(), "serial-123")
	if err != nil || !revoked {
		t.Fatalf("expected serial-123 to be revoked (revoked=%v, err=%v)", revoked, err)
	}
	notRevoked, err := ca2.IsCertificateRevoked(context.Background(), "serial-999")
	if err != nil || notRevoked {
		t.Fatalf("expected serial-999 not to be revoked (revoked=%v, err=%v)", notRevoked, err)
	}
}
