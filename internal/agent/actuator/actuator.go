// SPDX-License-Identifier: Apache-2.0

package actuator

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ActuatorConfig configures the remediation actuator service.
type ActuatorConfig struct {
	AllowedActions map[string]bool // Local policy ceiling allowlist
	DryRunDefault  bool
}

// Actuator coordinates signature validation, local policy verification, execution, and audit logging.
type Actuator struct {
	cfg       ActuatorConfig
	verifier  TaskVerifier
	executor  ActionExecutor
	audit     *AuditLogger
	logger    *slog.Logger
	seenTasks map[string]time.Time
	mu        sync.Mutex
}

// NewActuator constructs an Actuator service instance.
func NewActuator(
	cfg ActuatorConfig,
	verifier TaskVerifier,
	executor ActionExecutor,
	audit *AuditLogger,
	logger *slog.Logger,
) *Actuator {
	if executor == nil {
		executor = NewSystemExecutor()
	}
	return &Actuator{
		cfg:       cfg,
		verifier:  verifier,
		executor:  executor,
		audit:     audit,
		logger:    logger,
		seenTasks: make(map[string]time.Time),
	}
}

func (a *Actuator) checkAndRecordTask(taskID string, expiresAt time.Time) bool {
	if taskID == "" {
		return true
	}
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, exp := range a.seenTasks {
		if now.After(exp) {
			delete(a.seenTasks, id)
		}
	}
	if _, exists := a.seenTasks[taskID]; exists {
		return false
	}
	a.seenTasks[taskID] = expiresAt
	return true
}

// Handle processes an incoming remediation task request.
func (a *Actuator) Handle(ctx context.Context, task SignedActionTask) (ExecutionResult, error) {
	start := time.Now()
	effectiveDryRun := task.DryRun || a.cfg.DryRunDefault
	effectiveTask := task
	effectiveTask.DryRun = effectiveDryRun

	res := ExecutionResult{
		TaskID:     task.TaskID,
		DryRun:     effectiveDryRun,
		ExecutedAt: start,
	}

	// 1. Verify Cryptographic Signature and Timestamps (against original signed task)
	if err := a.verifier.Verify(task); err != nil {
		a.logger.Warn("remediation task signature rejected",
			slog.String("task_id", task.TaskID),
			slog.Any("error", err),
		)
		if a.audit != nil {
			_, _ = a.audit.Log(effectiveTask, "rejected_signature", err.Error())
		}
		res.Success = false
		res.ErrorMessage = err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res, err
	}

	// 2. Reject replayed task IDs within the signature validity window
	if !a.checkAndRecordTask(task.TaskID, task.ExpiresAt) {
		err := fmt.Errorf("%w: task %q", ErrTaskReplayed, task.TaskID)
		a.logger.Warn("remediation task replay rejected", slog.String("task_id", task.TaskID))
		if a.audit != nil {
			_, _ = a.audit.Log(effectiveTask, "rejected_replay", err.Error())
		}
		res.Success = false
		res.ErrorMessage = err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res, err
	}

	// 3. Enforce Local Security Policy Ceiling
	if !a.cfg.AllowedActions[task.ActionType] {
		err := fmt.Errorf("%w: action %q is not in local policy allowlist",
			ErrActionDeniedByCeiling, task.ActionType)
		a.logger.Warn("remediation task rejected by local policy ceiling",
			slog.String("task_id", task.TaskID),
			slog.String("action_type", task.ActionType),
		)
		if a.audit != nil {
			_, _ = a.audit.Log(effectiveTask, "denied_by_policy", err.Error())
		}
		res.Success = false
		res.ErrorMessage = err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res, err
	}

	// 4. Execute Action using effectiveTask so DryRunDefault is always honored
	output, err := a.executor.Execute(ctx, effectiveTask)
	res.DurationMs = time.Since(start).Milliseconds()

	if err != nil {
		a.logger.Error("remediation action failed",
			slog.String("task_id", task.TaskID),
			slog.Any("error", err),
		)
		if a.audit != nil {
			_, _ = a.audit.Log(effectiveTask, "failed", err.Error())
		}
		res.Success = false
		res.ErrorMessage = err.Error()
		return res, err
	}

	// 5. Record Successful Execution in Audit Log
	outcome := "executed"
	if res.DryRun {
		outcome = "dry_run"
	}

	if a.audit != nil {
		_, _ = a.audit.Log(effectiveTask, outcome, "")
	}

	res.Success = true
	res.Output = output
	a.logger.Info("remediation task completed successfully",
		slog.String("task_id", task.TaskID),
		slog.String("action_type", task.ActionType),
		slog.Bool("dry_run", res.DryRun),
	)

	return res, nil
}
