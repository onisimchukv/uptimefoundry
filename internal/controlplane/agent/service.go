// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/onisimchukv/uptimefoundry/internal/agent/protocol"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
)

// ActiveAgent tracks a live agent connection on the control plane.
type ActiveAgent struct {
	AgentID      string
	LastSeen     time.Time
	Tier         int
	HealthStatus string
	Capabilities map[string]any
	DropCounters map[string]uint64
	WALBytes     int64
	ShedLevel    int
}

// IngestionService coordinates agent messages, persistence, and policy distribution.
type IngestionService struct {
	ca              *CA
	resourceRepo    ports.ResourceRepository
	remediationRepo ports.RemediationRepository
	taskStore       TaskStore
	activeAgents    map[string]*ActiveAgent
	pendingTasks    map[string][]*protocol.TaskPayload
	remotePolicy    *protocol.PolicyPayload
	logger          *slog.Logger
	mu              sync.RWMutex
}

// SetTaskStore attaches a persistent TaskStore (PostgreSQL) for queued tasks and active agent heartbeats.
func (s *IngestionService) SetTaskStore(store TaskStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taskStore = store
}

// NewIngestionService creates a new agent ingestion coordinator.
func NewIngestionService(ca *CA, resourceRepo ports.ResourceRepository, logger *slog.Logger) *IngestionService {
	// Default Remote Policy
	defaultPolicy := &protocol.PolicyPayload{
		Version:     1,
		ConfigJSON:  `{"modules":{"discovery":{"allowed":true},"flows":{"allowed":true}},"ebpf":{"max_tier":1}}`,
		GeneratedAt: time.Now().UTC(),
	}

	return &IngestionService{
		ca:           ca,
		resourceRepo: resourceRepo,
		activeAgents: make(map[string]*ActiveAgent),
		pendingTasks: make(map[string][]*protocol.TaskPayload),
		remotePolicy: defaultPolicy,
		logger:       logger,
	}
}

// ErrMissingAgentID is returned when an agent message does not carry an agent ID.
var ErrMissingAgentID = errors.New("message is missing agent_id")

// HandleMessage processes a multiplexed message from an agent and produces the appropriate response.
func (s *IngestionService) HandleMessage(ctx context.Context, msg *protocol.AgentMessage) (*protocol.ServerMessage, error) {
	if msg == nil {
		return nil, fmt.Errorf("nil message received")
	}

	// Defense-in-depth: the agent message channel is not protected by operator
	// JWT auth, so every message must come from an agent that completed
	// bootstrap enrollment. Without this check any unauthenticated caller
	// could impersonate an arbitrary AgentID: stealing queued remediation
	// tasks, forging task results, and injecting inventory/topology.
	if msg.AgentID == "" {
		return nil, ErrMissingAgentID
	}
	if s.ca == nil {
		return nil, fmt.Errorf("agent CA unavailable; cannot verify enrollment")
	}
	enrolled, err := s.ca.IsEnrolled(ctx, msg.AgentID)
	if err != nil {
		return nil, fmt.Errorf("verify agent enrollment: %w", err)
	}
	if !enrolled {
		s.logger.Warn("rejected message from unenrolled agent",
			slog.String("agent_id", msg.AgentID),
			slog.String("class", string(msg.Class)),
		)
		return nil, fmt.Errorf("%w: %s", ErrUnenrolledAgent, msg.AgentID)
	}

	resp := &protocol.ServerMessage{
		AckSequence: msg.Sequence,
		AckClass:    msg.Class,
	}

	// Attach next pending operational task addressed specifically to this agent (never steal another agent's task).
	s.mu.RLock()
	store := s.taskStore
	s.mu.RUnlock()

	if store != nil {
		task, err := store.ClaimNextTask(ctx, msg.AgentID, time.Now().UTC())
		if err != nil {
			s.logger.Warn("failed to claim next pending task from store",
				slog.String("agent_id", msg.AgentID),
				slog.Any("error", err),
			)
		} else if task != nil {
			resp.Task = task
		}
	} else {
		s.mu.Lock()
		if tasks, ok := s.pendingTasks[msg.AgentID]; ok && len(tasks) > 0 {
			resp.Task = tasks[0]
			s.pendingTasks[msg.AgentID] = tasks[1:]
			if len(s.pendingTasks[msg.AgentID]) == 0 {
				delete(s.pendingTasks, msg.AgentID)
			}
		}
		s.mu.Unlock()
	}

	switch msg.Class {
	case protocol.ClassRegister:
		return s.handleRegister(ctx, msg, resp)

	case protocol.ClassHeartbeat:
		return s.handleHeartbeat(ctx, msg, resp)

	case protocol.ClassInventory:
		return s.handleInventory(ctx, msg, resp)

	case protocol.ClassFlow:
		return s.handleFlow(ctx, msg, resp)

	case protocol.ClassCertRenew:
		return s.handleCertRenew(ctx, msg, resp)

	case protocol.ClassTask:
		return s.handleTaskResult(ctx, msg, resp)

	default:
		return resp, nil
	}
}

func (s *IngestionService) handleRegister(ctx context.Context, msg *protocol.AgentMessage, resp *protocol.ServerMessage) (*protocol.ServerMessage, error) {
	reg := msg.Register
	if reg == nil {
		return nil, fmt.Errorf("missing register payload")
	}

	// Clone detection: if the agent presents a host fingerprint it must match
	// the one recorded at enrollment time.
	if reg.HostFingerprint != "" {
		enrolledFP, err := s.ca.EnrolledFingerprint(ctx, msg.AgentID)
		if err != nil {
			return nil, fmt.Errorf("lookup enrolled fingerprint: %w", err)
		}
		if enrolledFP != "" && enrolledFP != reg.HostFingerprint {
			s.logger.Warn("rejected registration from clone agent",
				slog.String("agent_id", msg.AgentID),
			)
			return nil, fmt.Errorf("clone detected: fingerprint mismatch for agent %s", msg.AgentID)
		}
	}

	agentState := &ActiveAgent{
		AgentID:      msg.AgentID,
		LastSeen:     time.Now().UTC(),
		Capabilities: reg.Capabilities,
		HealthStatus: "registered",
	}
	s.mu.Lock()
	s.activeAgents[msg.AgentID] = agentState
	policy := s.remotePolicy
	store := s.taskStore
	s.mu.Unlock()
	if store != nil {
		if err := store.UpsertActiveAgent(ctx, agentState); err != nil {
			s.logger.Warn("failed to persist registered agent state", slog.String("agent_id", msg.AgentID), slog.Any("error", err))
		}
	}

	s.logger.Info("agent registered successfully",
		slog.String("agent_id", msg.AgentID),
		slog.String("version", reg.AgentVersion),
		slog.String("host_fingerprint", reg.HostFingerprint),
	)

	// Send current remote policy to agent
	resp.Policy = policy
	return resp, nil
}

func (s *IngestionService) handleHeartbeat(ctx context.Context, msg *protocol.AgentMessage, resp *protocol.ServerMessage) (*protocol.ServerMessage, error) {
	hb := msg.Heartbeat
	if hb == nil {
		return resp, nil
	}

	var agentState *ActiveAgent
	s.mu.Lock()
	if agent, ok := s.activeAgents[msg.AgentID]; ok {
		agent.LastSeen = time.Now().UTC()
		agent.Tier = hb.CurrentTier
		agent.HealthStatus = hb.HealthStatus
		agent.DropCounters = hb.DropCounters
		agent.WALBytes = hb.WALBytes
		agent.ShedLevel = hb.ShedLevel
		agentState = agent
	} else {
		agentState = &ActiveAgent{
			AgentID:      msg.AgentID,
			LastSeen:     time.Now().UTC(),
			Tier:         hb.CurrentTier,
			HealthStatus: hb.HealthStatus,
			DropCounters: hb.DropCounters,
			WALBytes:     hb.WALBytes,
			ShedLevel:    hb.ShedLevel,
		}
		s.activeAgents[msg.AgentID] = agentState
	}
	store := s.taskStore
	s.mu.Unlock()
	if store != nil {
		if err := store.UpsertActiveAgent(ctx, agentState); err != nil {
			s.logger.Warn("failed to persist agent heartbeat", slog.String("agent_id", msg.AgentID), slog.Any("error", err))
		}
	}

	s.logger.Debug("received agent heartbeat",
		slog.String("agent_id", msg.AgentID),
		slog.String("health", hb.HealthStatus),
		slog.Int("tier", hb.CurrentTier),
		slog.Int64("wal_bytes", hb.WALBytes),
	)

	return resp, nil
}

func (s *IngestionService) handleInventory(ctx context.Context, msg *protocol.AgentMessage, resp *protocol.ServerMessage) (*protocol.ServerMessage, error) {
	inv := msg.Inventory
	if inv == nil || s.resourceRepo == nil {
		return resp, nil
	}

	// Persist upserted resources
	for _, res := range inv.UpsertedResources {
		if err := s.resourceRepo.UpsertResource(ctx, res); err != nil {
			s.logger.Warn("failed to persist resource from agent inventory",
				slog.String("agent_id", msg.AgentID),
				slog.String("resource", res.Name),
				slog.Any("error", err),
			)
		}
	}

	// Persist relationships
	for _, rel := range inv.Relationships {
		if err := s.resourceRepo.UpsertRelationship(ctx, rel); err != nil {
			s.logger.Warn("failed to persist relationship from agent inventory",
				slog.String("agent_id", msg.AgentID),
				slog.String("rel_id", rel.ID),
				slog.Any("error", err),
			)
		}
	}

	s.logger.Info("persisted agent inventory delta",
		slog.String("agent_id", msg.AgentID),
		slog.Int("resources", len(inv.UpsertedResources)),
		slog.Int("relationships", len(inv.Relationships)),
	)

	return resp, nil
}

func (s *IngestionService) handleFlow(ctx context.Context, msg *protocol.AgentMessage, resp *protocol.ServerMessage) (*protocol.ServerMessage, error) {
	flow := msg.Flow
	if flow == nil || s.resourceRepo == nil {
		return resp, nil
	}

	now := time.Now().UTC()
	for _, edge := range flow.Edges {
		rel := &models.Relationship{
			ID:               uuid.NewSHA1(uuid.NameSpaceDNS, []byte(edge.SourceWorkload+":"+edge.DestWorkload+":"+edge.Protocol)).String(),
			SourceResourceID: edge.SourceWorkload,
			TargetResourceID: edge.DestWorkload,
			RelationshipType: models.RelConnectsTo,
			Confidence:       1.0,
			EvidenceSource:   "ebpf_flow_tracker",
			ValidFrom:        edge.FirstSeen,
			Weight:           edge.MeanRTTMs, // Network latency RTT in ms
			Attributes: map[string]any{
				"min_rtt_ms":   edge.MinRTTMs,
				"p95_rtt_ms":   edge.P95RTTMs,
				"bytes_sent":   edge.BytesSent,
				"bytes_recv":   edge.BytesRecv,
				"retransmits":  edge.Retransmits,
				"dest_port":    edge.DestPort,
				"protocol":     edge.Protocol,
				"service_vip":  edge.ServiceVIP,
				"last_updated": now,
			},
		}

		if err := s.resourceRepo.UpsertRelationship(ctx, rel); err != nil {
			s.logger.Warn("failed to upsert flow edge",
				slog.String("source", edge.SourceWorkload),
				slog.String("dest", edge.DestWorkload),
				slog.Any("error", err),
			)
		}
	}

	s.logger.Info("persisted agent flow delta",
		slog.String("agent_id", msg.AgentID),
		slog.Int("edges", len(flow.Edges)),
	)

	return resp, nil
}

func (s *IngestionService) handleCertRenew(ctx context.Context, msg *protocol.AgentMessage, resp *protocol.ServerMessage) (*protocol.ServerMessage, error) {
	renewReq := msg.CertRenew
	if renewReq == nil {
		return nil, fmt.Errorf("missing cert renew payload")
	}

	certPEM, expiresAt, err := s.ca.RenewCertificateContext(ctx, msg.AgentID, renewReq.HostFingerprint, renewReq.CSR)
	if err != nil {
		return nil, fmt.Errorf("certificate renewal failed: %w", err)
	}

	resp.CertRenewResp = &protocol.CertRenewResponse{
		CertificateChain: [][]byte{certPEM},
		ExpiresAt:        expiresAt,
	}

	s.logger.Info("renewed agent certificate",
		slog.String("agent_id", msg.AgentID),
		slog.Time("expires_at", expiresAt),
	)

	return resp, nil
}

// ActiveAgents returns a snapshot of connected agents and their health.
func (s *IngestionService) ActiveAgents() []*ActiveAgent {
	s.mu.RLock()
	store := s.taskStore
	s.mu.RUnlock()

	if store != nil {
		if list, err := store.ListActiveAgents(context.Background()); err == nil {
			return list
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []*ActiveAgent
	for _, a := range s.activeAgents {
		list = append(list, a)
	}
	return list
}

// SetRemediationRepo wires the repository for tracking and updating remediation outcomes.
func (s *IngestionService) SetRemediationRepo(repo ports.RemediationRepository) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remediationRepo = repo
}

// QueueTask enqueues a signed operational task for delivery to the designated agent.
// Returns the resolved target agentID (empty string if no target agent is specified or known).
func (s *IngestionService) QueueTask(agentID string, task *protocol.TaskPayload) string {
	resolved, _ := s.QueueTaskContext(context.Background(), agentID, task)
	return resolved
}

// QueueTaskContext enqueues a signed operational task and persists it when a TaskStore is attached.
func (s *IngestionService) QueueTaskContext(ctx context.Context, agentID string, task *protocol.TaskPayload) (string, error) {
	if task == nil {
		return "", nil
	}
	s.mu.Lock()
	targetID := agentID
	if targetID == "" {
		for id := range s.activeAgents {
			targetID = id
			break
		}
	}
	store := s.taskStore
	if targetID == "" {
		s.mu.Unlock()
		return "", errors.New("no target agent specified or registered")
	}
	if store == nil {
		s.pendingTasks[targetID] = append(s.pendingTasks[targetID], task)
	}
	s.mu.Unlock()

	if store != nil {
		if err := store.EnqueueTask(ctx, targetID, task); err != nil {
			return "", err
		}
	}

	s.logger.Info("enqueued operational task for agent",
		slog.String("target_agent", targetID),
		slog.String("task_id", task.TaskID),
		slog.String("task_type", task.TaskType),
	)
	return targetID, nil
}

func (s *IngestionService) handleTaskResult(ctx context.Context, msg *protocol.AgentMessage, resp *protocol.ServerMessage) (*protocol.ServerMessage, error) {
	taskRes := msg.TaskResult
	if taskRes == nil {
		return resp, nil
	}

	s.logger.Info("received task execution result from agent",
		slog.String("agent_id", msg.AgentID),
		slog.String("task_id", taskRes.TaskID),
		slog.String("status", taskRes.Status),
		slog.Bool("success", taskRes.Success),
		slog.String("output", taskRes.Output),
		slog.String("error", taskRes.ErrorMessage),
	)

	s.mu.RLock()
	remRepo := s.remediationRepo
	store := s.taskStore
	s.mu.RUnlock()

	if store != nil {
		success := taskRes.Success && taskRes.Status != "failed" && taskRes.ErrorMessage == ""
		completedAt := taskRes.CompletedAt
		if completedAt.IsZero() {
			completedAt = time.Now().UTC()
		}
		if err := store.CompleteTask(ctx, taskRes.TaskID, success, taskRes.ErrorMessage, completedAt); err != nil {
			s.logger.Error("failed to update persisted task status",
				slog.String("task_id", taskRes.TaskID),
				slog.Any("error", err),
			)
		}
	}

	if remRepo != nil {
		resData := map[string]any{
			"agent_id":     msg.AgentID,
			"status":       taskRes.Status,
			"success":      taskRes.Success,
			"dry_run":      taskRes.DryRun,
			"output":       taskRes.Output,
			"duration_ms":  taskRes.DurationMs,
			"executed_at":  taskRes.ExecutedAt,
			"completed_at": taskRes.CompletedAt,
		}

		var execErr error
		if !taskRes.Success || taskRes.Status == "failed" || taskRes.ErrorMessage != "" {
			if taskRes.ErrorMessage != "" {
				execErr = errors.New(taskRes.ErrorMessage)
			} else {
				execErr = fmt.Errorf("task failed with status %s", taskRes.Status)
			}
		}

		if err := remRepo.RecordExecution(ctx, taskRes.TaskID, resData, execErr); err != nil {
			s.logger.Error("failed to record remediation execution in repository",
				slog.String("task_id", taskRes.TaskID),
				slog.Any("error", err),
			)
		}
	}

	return resp, nil
}
