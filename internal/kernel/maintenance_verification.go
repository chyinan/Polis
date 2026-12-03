package kernel

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

// RetryMaintenanceWork releases only a stopped, blocked repair assignment. The
// normal dispatch path creates the next session, assigns its generation and epoch.
func (k *Kernel) RetryMaintenanceWork(ctx context.Context, companyID, caseID, requestID string) error {
	_, err := k.TXWrite(ctx, Scope{companyID}, nil, requestID, "maintenance.retry", caseID, func(tx pgx.Tx) (Receipt, error) {
		c, err := scanMaintenanceCase(tx.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.id=$2", companyID, caseID))
		if err != nil {
			return Receipt{}, err
		}
		if c.MissionState != "active" || c.Status == "approved" {
			return Receipt{}, core.Conflict
		}
		var taskID, state string
		err = tx.QueryRow(ctx, `SELECT id,state FROM tasks WHERE company_id=$1 AND mission_id=$2 AND owner=$3 AND kind='compat'`, companyID, c.MissionID, c.EmployeeID).Scan(&taskID, &state)
		if errors.Is(err, pgx.ErrNoRows) {
			// Start committed the active mission but dispatch has not prepared the assignment yet.
			return Receipt{ID: caseID, Status: "ready"}, nil
		}
		if err != nil {
			return Receipt{}, err
		}
		var settling bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM worker_sessions WHERE company_id=$1 AND task_id=$2 AND state IN ('reconcile_required','stopping'))`, companyID, taskID).Scan(&settling)
		if err != nil {
			return Receipt{}, err
		}
		if settling {
			return Receipt{}, core.Conflict
		}
		switch state {
		case "candidate", "ready", "working":
			return Receipt{ID: caseID, Status: state}, nil
		case "blocked":
			tag, err := tx.Exec(ctx, `UPDATE tasks SET state='ready',generation=generation+1 WHERE company_id=$1 AND id=$2
AND NOT EXISTS (SELECT 1 FROM worker_sessions WHERE company_id=$1 AND task_id=$2 AND state<>'stopped')`, companyID, taskID)
			if err != nil {
				return Receipt{}, err
			}
			if tag.RowsAffected() == 1 {
				return Receipt{ID: caseID, Status: "ready"}, nil
			}
		}
		return Receipt{}, core.Conflict
	})
	return err
}

// Claim checks each tool use against the employee chosen when the draft was bound.
// A previous receipt cannot restore access to a frozen candidate or a stopped session.
func (k *Kernel) ClaimMaintenanceCaseForWorker(ctx context.Context, b Binding, caseID, requestID string) (MaintenanceCase, error) {
	if !core.ValidID(caseID) || !core.ValidID(requestID) {
		return MaintenanceCase{}, core.Malformed
	}
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		return MaintenanceCase{}, err
	}
	defer tx.Rollback(ctx)
	if err = k.guard(ctx, tx, b.scope, &b); err != nil {
		return MaintenanceCase{}, err
	}
	c, err := maintenanceWorkerCase(ctx, tx, b, caseID)
	if err != nil {
		return MaintenanceCase{}, err
	}
	return c, tx.Commit(ctx)
}

func maintenanceWorkerCase(ctx context.Context, tx pgx.Tx, b Binding, caseID string) (MaintenanceCase, error) {
	c, err := scanMaintenanceCase(tx.QueryRow(ctx, maintenanceSelect+` JOIN tasks t ON t.company_id=c.company_id AND t.mission_id=c.mission_id
WHERE c.company_id=$1 AND c.id=$2 AND t.id=$3 AND c.employee_id=$4 AND t.owner=$4 AND t.kind='compat' AND t.state='working' AND m.state='active'`,
		b.scope.company, caseID, b.task, b.employee))
	if err != nil {
		return MaintenanceCase{}, err
	}
	if c.Status != "queued" && c.Status != "verification_failed" {
		return MaintenanceCase{}, core.Conflict
	}
	return c, nil
}

func validMaintenanceEvidence(e MaintenanceCandidateEvidence) bool {
	if !maintenanceCommitID.MatchString(e.BaseCommit) || e.ExpectedRevision < 0 ||
		!validMaintenanceText(e.Diff, 512<<10) || !validMaintenanceText(e.TestEvidence, 128<<10) || strings.TrimSpace(e.TestEvidence) == "" {
		return false
	}
	if e.CandidateCommit != "" && !maintenanceCommitID.MatchString(e.CandidateCommit) {
		return false
	}
	return !e.Passed || (e.CandidateCommit != "" && e.BaseCommit != e.CandidateCommit && strings.TrimSpace(e.Diff) != "")
}

func (k *Kernel) RecordMaintenanceCandidateForWorker(ctx context.Context, b Binding, caseID string, evidence MaintenanceCandidateEvidence, requestID string) (MaintenanceCase, error) {
	if !core.ValidID(caseID) || !validMaintenanceEvidence(evidence) {
		return MaintenanceCase{}, core.Malformed
	}
	companyID := b.scope.company
	input := struct {
		CaseID   string
		Revision int64
		Evidence MaintenanceCandidateEvidence
	}{caseID, evidence.ExpectedRevision, evidence}
	r, err := k.TXWrite(ctx, b.scope, &b, requestID, "maintenance.verify", input, func(tx pgx.Tx) (Receipt, error) {
		if _, err := maintenanceWorkerCase(ctx, tx, b, caseID); err != nil {
			return Receipt{}, err
		}
		status := "verification_failed"
		if evidence.Passed {
			status = "candidate"
		}
		tag, err := tx.Exec(ctx, `UPDATE maintenance_cases c SET status=$3,candidate_commit=$4,diff=$5,test_evidence=$6,passed=$7,
revision=revision+1,updated_at=now() WHERE c.company_id=$1 AND c.id=$2 AND c.base_commit=$8 AND c.revision=$9
AND c.status IN ('queued','verification_failed') AND EXISTS(SELECT 1 FROM missions WHERE company_id=c.company_id AND id=c.mission_id AND state='active')`,
			companyID, caseID, status, evidence.CandidateCommit, evidence.Diff, evidence.TestEvidence, evidence.Passed, evidence.BaseCommit, evidence.ExpectedRevision)
		if err != nil {
			return Receipt{}, err
		}
		if tag.RowsAffected() != 1 {
			return Receipt{}, core.Conflict
		}
		if evidence.Passed {
			_, err = tx.Exec(ctx, `UPDATE tasks t SET state='candidate' FROM maintenance_cases c WHERE c.company_id=$1 AND c.id=$2
AND t.company_id=c.company_id AND t.mission_id=c.mission_id AND t.owner=c.employee_id AND t.kind='compat' AND t.state='working'`, companyID, caseID)
		}
		return Receipt{ID: caseID, Status: status, Revision: evidence.ExpectedRevision + 1}, err
	})
	if err != nil {
		return MaintenanceCase{}, err
	}
	return k.GetMaintenanceCase(ctx, companyID, r.ID)
}

// Approval is a local owner action. The same transaction closes the repair mission
// and fences its remaining worker callbacks through the normal active-mission check.
func (k *Kernel) ApproveMaintenanceCandidate(ctx context.Context, companyID, caseID, candidateCommit, requestID string) (MaintenanceCase, error) {
	return k.reviewMaintenanceCandidate(ctx, companyID, caseID, candidateCommit, requestID, true)
}

func (k *Kernel) RejectMaintenanceCandidate(ctx context.Context, companyID, caseID, candidateCommit, requestID string) (MaintenanceCase, error) {
	return k.reviewMaintenanceCandidate(ctx, companyID, caseID, candidateCommit, requestID, false)
}

func (k *Kernel) reviewMaintenanceCandidate(ctx context.Context, companyID, caseID, candidateCommit, requestID string, approve bool) (MaintenanceCase, error) {
	if !core.ValidID(caseID) || !maintenanceCommitID.MatchString(candidateCommit) {
		return MaintenanceCase{}, core.Malformed
	}
	operation, decision, missionState, taskState, missionEvent := "maintenance.approve", "approved", "succeeded", "completed", "mission.succeeded"
	if !approve {
		operation, decision, missionState, taskState, missionEvent = "maintenance.reject", "rejected", "cancelled", "cancelled", "mission.cancel"
	}
	r, err := k.TXWrite(ctx, Scope{companyID}, nil, requestID, operation, []string{caseID, candidateCommit}, func(tx pgx.Tx) (Receipt, error) {
		c, err := scanMaintenanceCase(tx.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.id=$2", companyID, caseID))
		if err != nil {
			return Receipt{}, err
		}
		if !c.Evidence.Passed || c.Evidence.CandidateCommit != candidateCommit {
			return Receipt{}, core.Conflict
		}
		if c.Status == decision {
			return Receipt{ID: caseID, Status: c.Status, Revision: c.Revision}, nil
		}
		if c.IsEvolution || (c.ManagerName != "" && c.MissionState == "active") {
			return Receipt{}, core.ConflictError{CurrentState: "manager_review", Reason: "该候选由直属负责人审核。"}
		}
		if c.Status != "candidate" || (c.MissionState != "active" && c.MissionState != "paused" && (approve || c.MissionState != "cancelled")) {
			return Receipt{}, core.Conflict
		}
		if _, err = tx.Exec(ctx, `UPDATE maintenance_cases SET status=$3,updated_at=now() WHERE company_id=$1 AND id=$2`, companyID, caseID, decision); err != nil {
			return Receipt{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE missions SET state=$3 WHERE company_id=$1 AND id=$2`, companyID, c.MissionID, missionState); err != nil {
			return Receipt{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE tasks SET state=$4 WHERE company_id=$1 AND mission_id=$2 AND owner=$3 AND kind='compat' AND state='candidate'`, companyID, c.MissionID, c.EmployeeID, taskState); err != nil {
			return Receipt{}, err
		}
		if c.MissionState != missionState {
			if err = appendEvent(ctx, tx, Scope{companyID}, missionEvent, Receipt{ID: c.MissionID, Status: missionState}); err != nil {
				return Receipt{}, err
			}
		}
		return Receipt{ID: caseID, Status: decision, Revision: c.Revision}, nil
	})
	if err != nil {
		return MaintenanceCase{}, err
	}
	return k.GetMaintenanceCase(ctx, companyID, r.ID)
}
