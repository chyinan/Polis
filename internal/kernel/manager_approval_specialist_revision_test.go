package kernel

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"polis/internal/core"
)

func TestManagerApprovalReportsSpecialistRevision(t *testing.T) {
	ctx := context.Background()
	scope := Scope{company: "company"}
	review := Task{ID: "review", Mission: "mission", Owner: "emp-planning", FlowPhase: "review"}
	submission := []byte(`{"decision":"approve","instructions":"同意合入"}`)
	kernel := &Kernel{}

	tx := &managerSpecialistApprovalTx{impact: "approve", acceptance: "revise"}
	err := kernel.handleManagerSubmission(ctx, tx, scope, review, submission)
	if err == nil || tx.approved {
		t.Fatalf("specialist revise must block candidate approval, got err=%v approved=%t", err, tx.approved)
	}
	rejection, code := productDeliveryCodeRejection(wrapDeliveryError("publication", err))
	if code != core.Denied || rejection.ReasonCode != "specialist_approval_required" || rejection.FailingField != "decision" {
		t.Fatalf("expected POLICY_DENIED for specialist_approval_required on decision, got %v %+v", code, rejection)
	}
	for _, guidance := range []string{"specialist conclusions", "pending reviews", "decision to revise", "concrete changes in instructions", "workspace_check again", "task_submit"} {
		if !strings.Contains(rejection.ActionableSummary, guidance) {
			t.Errorf("missing guidance %q in %q", guidance, rejection.ActionableSummary)
		}
	}

	control := &managerSpecialistApprovalTx{impact: "approve", acceptance: "approve"}
	if err := kernel.handleManagerSubmission(ctx, control, scope, review, submission); err != nil || !control.approved {
		t.Fatalf("two specialist approvals should allow candidate approval, got err=%v approved=%t", err, control.approved)
	}
}

type managerSpecialistApprovalTx struct {
	maintenanceReviseTx
	impact     string
	acceptance string
	approved   bool
}

func (tx *managerSpecialistApprovalTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	switch {
	case strings.HasPrefix(sql, "SELECT EXISTS(SELECT 1 FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3"):
		return maintenanceReviseRow{tx.impact != "approve" || tx.acceptance != "approve"}
	case strings.HasPrefix(sql, "SELECT i FROM unnest"):
		// The manager has read every page of the verified patch.
		return maintenanceReviseErrorRow{pgx.ErrNoRows}
	default:
		return tx.maintenanceReviseTx.QueryRow(ctx, sql, args...)
	}
}

func (tx *managerSpecialistApprovalTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "UPDATE maintenance_cases SET status='approved'") && args[1] == "maintenance-case" {
		tx.approved = true
	}
	return tx.maintenanceReviseTx.Exec(ctx, sql, args...)
}
