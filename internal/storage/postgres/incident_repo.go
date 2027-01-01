// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/core/models"
)

// IncidentRepo manages persistence for incidents, investigations, and remediation proposals.
type IncidentRepo struct {
	db     *DB
	logger *slog.Logger
}

// NewIncidentRepo constructs an IncidentRepo.
func NewIncidentRepo(db *DB, logger *slog.Logger) *IncidentRepo {
	return &IncidentRepo{
		db:     db,
		logger: logger,
	}
}

// CreateIncident creates a new incident.
func (r *IncidentRepo) CreateIncident(ctx context.Context, inc *models.Incident) error {
	attrsJSON, _ := json.Marshal(inc.Attributes)
	now := time.Now().UTC()
	if inc.DetectedAt.IsZero() {
		inc.DetectedAt = now
	}

	query := `
		INSERT INTO incidents (
			environment_id, title, description, severity, status, source, primary_resource_id, detected_at, attributes
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9
		) RETURNING id
	`

	err := r.db.Pool.QueryRow(ctx, query,
		inc.EnvironmentID,
		inc.Title,
		inc.Description,
		string(inc.Severity),
		string(inc.Status),
		inc.Source,
		inc.PrimaryResourceID,
		inc.DetectedAt,
		attrsJSON,
	).Scan(&inc.ID)

	if err != nil {
		return fmt.Errorf("create incident: %w", err)
	}

	return nil
}

// GetIncidentByID retrieves an incident by UUID.
func (r *IncidentRepo) GetIncidentByID(ctx context.Context, id string) (*models.Incident, error) {
	query := `
		SELECT id, environment_id, title, description, severity, status, source, primary_resource_id, detected_at, resolved_at, attributes
		FROM incidents
		WHERE id = $1
	`

	var inc models.Incident
	var primaryRes *string
	var sev, stat string
	var attrsRaw []byte

	err := r.db.Pool.QueryRow(ctx, query, id).Scan(
		&inc.ID,
		&inc.EnvironmentID,
		&inc.Title,
		&inc.Description,
		&sev,
		&stat,
		&inc.Source,
		&primaryRes,
		&inc.DetectedAt,
		&inc.ResolvedAt,
		&attrsRaw,
	)
	if err != nil {
		return nil, fmt.Errorf("get incident by id %q: %w", id, err)
	}

	inc.Severity = models.IncidentSeverity(sev)
	inc.Status = models.IncidentStatus(stat)
	if primaryRes != nil {
		inc.PrimaryResourceID = *primaryRes
	}
	if len(attrsRaw) > 0 {
		_ = json.Unmarshal(attrsRaw, &inc.Attributes)
	}

	return &inc, nil
}

// ListIncidents lists incidents filtered by environment and status.
func (r *IncidentRepo) ListIncidents(ctx context.Context, envID string, status models.IncidentStatus, limit, offset int) ([]*models.Incident, error) {
	if limit <= 0 {
		limit = 50
	}

	query := `
		SELECT id, environment_id, title, description, severity, status, source, primary_resource_id, detected_at, resolved_at, attributes
		FROM incidents
		WHERE ($1 = '' OR environment_id = $1::uuid)
		  AND ($2 = '' OR status = $2)
		ORDER BY detected_at DESC
		LIMIT $3 OFFSET $4
	`

	rows, err := r.db.Pool.Query(ctx, query, envID, string(status), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list incidents: %w", err)
	}
	defer rows.Close()

	var incidents []*models.Incident
	for rows.Next() {
		var inc models.Incident
		var primaryRes *string
		var sev, stat string
		var attrsRaw []byte

		if err := rows.Scan(
			&inc.ID,
			&inc.EnvironmentID,
			&inc.Title,
			&inc.Description,
			&sev,
			&stat,
			&inc.Source,
			&primaryRes,
			&inc.DetectedAt,
			&inc.ResolvedAt,
			&attrsRaw,
		); err != nil {
			return nil, err
		}

		inc.Severity = models.IncidentSeverity(sev)
		inc.Status = models.IncidentStatus(stat)
		if primaryRes != nil {
			inc.PrimaryResourceID = *primaryRes
		}
		if len(attrsRaw) > 0 {
			_ = json.Unmarshal(attrsRaw, &inc.Attributes)
		}
		incidents = append(incidents, &inc)
	}

	return incidents, rows.Err()
}

// UpdateIncidentStatus modifies an incident status.
func (r *IncidentRepo) UpdateIncidentStatus(ctx context.Context, id string, status models.IncidentStatus) error {
	var resolvedAt *time.Time
	if status == models.StatusResolved || status == models.StatusClosed {
		now := time.Now().UTC()
		resolvedAt = &now
	}

	query := `
		UPDATE incidents
		SET status = $1, resolved_at = COALESCE($2, resolved_at)
		WHERE id = $3
	`
	_, err := r.db.Pool.Exec(ctx, query, string(status), resolvedAt, id)
	return err
}

// UpdateIncident updates mutable fields on an incident (status, description, attributes).
func (r *IncidentRepo) UpdateIncident(ctx context.Context, id string, status models.IncidentStatus, description *string, attrs map[string]any) (*models.Incident, error) {
	inc, err := r.GetIncidentByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if status != "" {
		inc.Status = status
		if status == models.StatusResolved || status == models.StatusClosed {
			now := time.Now().UTC()
			inc.ResolvedAt = &now
		}
	}
	if description != nil {
		inc.Description = *description
	}
	if attrs != nil {
		if inc.Attributes == nil {
			inc.Attributes = make(map[string]any)
		}
		for k, v := range attrs {
			inc.Attributes[k] = v
		}
	}
	attrsJSON, _ := json.Marshal(inc.Attributes)
	query := `
		UPDATE incidents
		SET status = $1, description = $2, attributes = $3, resolved_at = $4
		WHERE id = $5
	`
	if _, err := r.db.Pool.Exec(ctx, query, string(inc.Status), inc.Description, attrsJSON, inc.ResolvedAt, id); err != nil {
		return nil, fmt.Errorf("update incident %q: %w", id, err)
	}
	return inc, nil
}

// DeleteIncident deletes an incident by ID.
func (r *IncidentRepo) DeleteIncident(ctx context.Context, id string) error {
	res, err := r.db.Pool.Exec(ctx, `DELETE FROM incidents WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete incident %q: %w", id, err)
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("incident %q not found", id)
	}
	return nil
}

// CreateInvestigation creates an investigation run for an incident.
func (r *IncidentRepo) CreateInvestigation(ctx context.Context, inv *models.Investigation) error {
	hypoJSON, _ := json.Marshal(inv.Hypotheses)
	bundleJSON, _ := json.Marshal(inv.EvidenceBundle)
	metaJSON, _ := json.Marshal(inv.ModelMetadata)

	now := time.Now().UTC()
	if inv.StartedAt.IsZero() {
		inv.StartedAt = now
	}

	query := `
		INSERT INTO investigations (
			incident_id, status, started_at, hypotheses, evidence_bundle, summary, confidence, model_metadata
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8
		) RETURNING id
	`

	return r.db.Pool.QueryRow(ctx, query,
		inv.IncidentID,
		string(inv.Status),
		inv.StartedAt,
		hypoJSON,
		bundleJSON,
		inv.Summary,
		inv.Confidence,
		metaJSON,
	).Scan(&inv.ID)
}

// GetInvestigationByID retrieves an investigation record.
func (r *IncidentRepo) GetInvestigationByID(ctx context.Context, id string) (*models.Investigation, error) {
	query := `
		SELECT id, incident_id, status, started_at, completed_at, hypotheses, evidence_bundle, summary, confidence, model_metadata
		FROM investigations
		WHERE id = $1
	`

	var inv models.Investigation
	var stat string
	var hypoRaw, bundleRaw, metaRaw []byte

	err := r.db.Pool.QueryRow(ctx, query, id).Scan(
		&inv.ID,
		&inv.IncidentID,
		&stat,
		&inv.StartedAt,
		&inv.CompletedAt,
		&hypoRaw,
		&bundleRaw,
		&inv.Summary,
		&inv.Confidence,
		&metaRaw,
	)
	if err != nil {
		return nil, fmt.Errorf("get investigation %q: %w", id, err)
	}

	inv.Status = models.InvestigationStatus(stat)
	if len(hypoRaw) > 0 {
		_ = json.Unmarshal(hypoRaw, &inv.Hypotheses)
	}
	if len(bundleRaw) > 0 {
		_ = json.Unmarshal(bundleRaw, &inv.EvidenceBundle)
	}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &inv.ModelMetadata)
	}

	return &inv, nil
}

// ListInvestigations returns a page of investigations filtered by status
// (empty status matches all) plus the total number of matching rows.
func (r *IncidentRepo) ListInvestigations(ctx context.Context, status string, limit, offset int) ([]*models.Investigation, int, error) {
	where := ""
	args := []any{}
	if status != "" {
		args = append(args, status)
		where = fmt.Sprintf("WHERE status = $%d", len(args))
	}

	var total int
	if err := r.db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM investigations "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count investigations: %w", err)
	}

	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	query := fmt.Sprintf(`
		SELECT id, incident_id, status, started_at, completed_at, hypotheses, evidence_bundle, summary, confidence, model_metadata
		FROM investigations
		%s
		ORDER BY started_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args))

	rows, err := r.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list investigations: %w", err)
	}
	defer rows.Close()

	var items []*models.Investigation
	for rows.Next() {
		var inv models.Investigation
		var stat string
		var hypoRaw, bundleRaw, metaRaw []byte
		if err := rows.Scan(
			&inv.ID,
			&inv.IncidentID,
			&stat,
			&inv.StartedAt,
			&inv.CompletedAt,
			&hypoRaw,
			&bundleRaw,
			&inv.Summary,
			&inv.Confidence,
			&metaRaw,
		); err != nil {
			return nil, 0, fmt.Errorf("scan investigation: %w", err)
		}
		inv.Status = models.InvestigationStatus(stat)
		if len(hypoRaw) > 0 {
			_ = json.Unmarshal(hypoRaw, &inv.Hypotheses)
		}
		if len(bundleRaw) > 0 {
			_ = json.Unmarshal(bundleRaw, &inv.EvidenceBundle)
		}
		if len(metaRaw) > 0 {
			_ = json.Unmarshal(metaRaw, &inv.ModelMetadata)
		}
		items = append(items, &inv)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate investigations: %w", err)
	}
	return items, total, nil
}

// SaveInvestigationResults updates an investigation record with completed findings.
func (r *IncidentRepo) SaveInvestigationResults(ctx context.Context, inv *models.Investigation) error {
	hypoJSON, _ := json.Marshal(inv.Hypotheses)
	bundleJSON, _ := json.Marshal(inv.EvidenceBundle)
	metaJSON, _ := json.Marshal(inv.ModelMetadata)

	now := time.Now().UTC()
	inv.CompletedAt = &now

	query := `
		UPDATE investigations
		SET status = $1, completed_at = $2, hypotheses = $3, evidence_bundle = $4, summary = $5, confidence = $6, model_metadata = $7
		WHERE id = $8
	`

	_, err := r.db.Pool.Exec(ctx, query,
		string(inv.Status),
		inv.CompletedAt,
		hypoJSON,
		bundleJSON,
		inv.Summary,
		inv.Confidence,
		metaJSON,
		inv.ID,
	)
	return err
}

// CreateProposal creates a human-in-the-loop remediation proposal.
func (r *IncidentRepo) CreateProposal(ctx context.Context, rem *models.Remediation) error {
	paramsJSON, _ := json.Marshal(rem.Parameters)
	now := time.Now().UTC()
	if rem.CreatedAt.IsZero() {
		rem.CreatedAt = now
	}

	query := `
		INSERT INTO remediations (
			investigation_id, title, action_type, parameters, status, proposed_by, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7
		) RETURNING id
	`

	return r.db.Pool.QueryRow(ctx, query,
		rem.InvestigationID,
		rem.Title,
		rem.ActionType,
		paramsJSON,
		string(rem.Status),
		rem.ProposedBy,
		rem.CreatedAt,
	).Scan(&rem.ID)
}

// GetProposalByID retrieves a remediation proposal by ID.
func (r *IncidentRepo) GetProposalByID(ctx context.Context, id string) (*models.Remediation, error) {
	query := `
		SELECT id, investigation_id, title, action_type, parameters, status, proposed_by,
		       approved_by, approved_at, approved_by_second, approved_at_second,
		       rejected_by, rejection_reason, cancelled_by, cancelled_at,
		       executed_at, execution_result, created_at
		FROM remediations
		WHERE id = $1
	`

	var rem models.Remediation
	var stat string
	var approvedBy, approvedBySecond, rejectedBy, rejectionReason, cancelledBy *string
	var paramsRaw, resRaw []byte

	err := r.db.Pool.QueryRow(ctx, query, id).Scan(
		&rem.ID,
		&rem.InvestigationID,
		&rem.Title,
		&rem.ActionType,
		&paramsRaw,
		&stat,
		&rem.ProposedBy,
		&approvedBy,
		&rem.ApprovedAt,
		&approvedBySecond,
		&rem.ApprovedAtSecond,
		&rejectedBy,
		&rejectionReason,
		&cancelledBy,
		&rem.CancelledAt,
		&rem.ExecutedAt,
		&resRaw,
		&rem.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get remediation proposal %q: %w", id, err)
	}

	if approvedBy != nil {
		rem.ApprovedBy = *approvedBy
	}
	if approvedBySecond != nil {
		rem.ApprovedBySecond = *approvedBySecond
	}
	if rejectedBy != nil {
		rem.RejectedBy = *rejectedBy
	}
	if rejectionReason != nil {
		rem.RejectionReason = *rejectionReason
	}
	if cancelledBy != nil {
		rem.CancelledBy = *cancelledBy
	}
	rem.Status = models.RemediationStatus(stat)
	if len(paramsRaw) > 0 {
		_ = json.Unmarshal(paramsRaw, &rem.Parameters)
	}
	if len(resRaw) > 0 {
		_ = json.Unmarshal(resRaw, &rem.ExecutionResult)
	}

	return &rem, nil
}

// ListProposals returns remediation proposals ordered newest-first, optionally filtered by status.
func (r *IncidentRepo) ListProposals(ctx context.Context, status models.RemediationStatus, limit, offset int) ([]*models.Remediation, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, investigation_id, title, action_type, parameters, status, proposed_by,
		       approved_by, approved_at, approved_by_second, approved_at_second,
		       rejected_by, rejection_reason, cancelled_by, cancelled_at,
		       executed_at, execution_result, created_at
		FROM remediations
		WHERE ($1 = '' OR status = $1)
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.db.Pool.Query(ctx, query, string(status), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list remediation proposals: %w", err)
	}
	defer rows.Close()

	var list []*models.Remediation
	for rows.Next() {
		var rem models.Remediation
		var stat string
		var approvedBy, approvedBySecond, rejectedBy, rejectionReason, cancelledBy *string
		var paramsRaw, resRaw []byte
		if err := rows.Scan(
			&rem.ID,
			&rem.InvestigationID,
			&rem.Title,
			&rem.ActionType,
			&paramsRaw,
			&stat,
			&rem.ProposedBy,
			&approvedBy,
			&rem.ApprovedAt,
			&approvedBySecond,
			&rem.ApprovedAtSecond,
			&rejectedBy,
			&rejectionReason,
			&cancelledBy,
			&rem.CancelledAt,
			&rem.ExecutedAt,
			&resRaw,
			&rem.CreatedAt,
		); err != nil {
			return nil, err
		}
		if approvedBy != nil {
			rem.ApprovedBy = *approvedBy
		}
		if approvedBySecond != nil {
			rem.ApprovedBySecond = *approvedBySecond
		}
		if rejectedBy != nil {
			rem.RejectedBy = *rejectedBy
		}
		if rejectionReason != nil {
			rem.RejectionReason = *rejectionReason
		}
		if cancelledBy != nil {
			rem.CancelledBy = *cancelledBy
		}
		rem.Status = models.RemediationStatus(stat)
		if len(paramsRaw) > 0 {
			_ = json.Unmarshal(paramsRaw, &rem.Parameters)
		}
		if len(resRaw) > 0 {
			_ = json.Unmarshal(resRaw, &rem.ExecutionResult)
		}
		list = append(list, &rem)
	}
	return list, rows.Err()
}

// ApproveProposal marks a proposal as approved (single-person approval).
func (r *IncidentRepo) ApproveProposal(ctx context.Context, id, approver string) error {
	_, err := r.ApproveProposalWithPolicy(ctx, id, approver, false)
	return err
}

// ApproveProposalWithPolicy applies single- or two-person approval rules and returns the updated status.
// When requireTwoPerson is true:
// - The proposer cannot self-approve.
// - First approval transitions pending_approval -> pending_second_approval.
// - Second approval must come from a distinct actor and transitions pending_second_approval -> approved.
func (r *IncidentRepo) ApproveProposalWithPolicy(ctx context.Context, id, approver string, requireTwoPerson bool) (models.RemediationStatus, error) {
	rem, err := r.GetProposalByID(ctx, id)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()

	if !requireTwoPerson {
		if rem.Status != models.RemediationPendingApproval {
			return "", fmt.Errorf("proposal %q not in pending_approval state (current: %s)", id, rem.Status)
		}
		query := `
			UPDATE remediations
			SET status = $1, approved_by = $2, approved_at = $3
			WHERE id = $4 AND status = 'pending_approval'
		`
		res, err := r.db.Pool.Exec(ctx, query, string(models.RemediationApproved), approver, now, id)
		if err != nil {
			return "", err
		}
		if res.RowsAffected() == 0 {
			return "", fmt.Errorf("proposal %q not found or not in pending_approval state", id)
		}
		return models.RemediationApproved, nil
	}

	if approver == rem.ProposedBy {
		return "", fmt.Errorf("two-person approval policy: proposer %q cannot approve their own remediation", approver)
	}

	switch rem.Status {
	case models.RemediationPendingApproval:
		query := `
			UPDATE remediations
			SET status = $1, approved_by = $2, approved_at = $3
			WHERE id = $4 AND status = 'pending_approval'
		`
		res, err := r.db.Pool.Exec(ctx, query, string(models.RemediationPendingSecondApproval), approver, now, id)
		if err != nil {
			return "", err
		}
		if res.RowsAffected() == 0 {
			return "", fmt.Errorf("proposal %q could not record first approval", id)
		}
		return models.RemediationPendingSecondApproval, nil

	case models.RemediationPendingSecondApproval:
		if rem.ApprovedBy == approver {
			return "", fmt.Errorf("two-person approval policy: second approver must differ from first approver %q", approver)
		}
		query := `
			UPDATE remediations
			SET status = $1, approved_by_second = $2, approved_at_second = $3
			WHERE id = $4 AND status = 'pending_second_approval'
		`
		res, err := r.db.Pool.Exec(ctx, query, string(models.RemediationApproved), approver, now, id)
		if err != nil {
			return "", err
		}
		if res.RowsAffected() == 0 {
			return "", fmt.Errorf("proposal %q could not record second approval", id)
		}
		return models.RemediationApproved, nil

	default:
		return "", fmt.Errorf("proposal %q cannot be approved from state %q", id, rem.Status)
	}
}

// RejectProposal marks a pending remediation proposal as rejected.
func (r *IncidentRepo) RejectProposal(ctx context.Context, id, actor, reason string) error {
	query := `
		UPDATE remediations
		SET status = $1, rejected_by = $2, rejection_reason = $3
		WHERE id = $4 AND status IN ('pending_approval', 'pending_second_approval')
	`
	res, err := r.db.Pool.Exec(ctx, query, string(models.RemediationRejected), actor, reason, id)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("proposal %q not found or not in a pending state", id)
	}
	return nil
}

// CancelProposal marks a pending or approved (not yet executed) remediation proposal as cancelled.
func (r *IncidentRepo) CancelProposal(ctx context.Context, id, actor string) error {
	now := time.Now().UTC()
	query := `
		UPDATE remediations
		SET status = $1, cancelled_by = $2, cancelled_at = $3
		WHERE id = $4 AND status IN ('pending_approval', 'pending_second_approval', 'approved')
	`
	res, err := r.db.Pool.Exec(ctx, query, string(models.RemediationCancelled), actor, now, id)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("proposal %q not found or already executed/closed", id)
	}
	return nil
}

// RecordExecution marks a proposal as executed or failed.
func (r *IncidentRepo) RecordExecution(ctx context.Context, id string, result map[string]any, execErr error) error {
	now := time.Now().UTC()
	status := models.RemediationExecuted
	if execErr != nil {
		status = models.RemediationFailed
		if result == nil {
			result = make(map[string]any)
		}
		result["error"] = execErr.Error()
	}

	resJSON, _ := json.Marshal(result)
	query := `
		UPDATE remediations
		SET status = $1, executed_at = $2, execution_result = $3
		WHERE id = $4
	`
	_, err := r.db.Pool.Exec(ctx, query, string(status), now, resJSON, id)
	return err
}
