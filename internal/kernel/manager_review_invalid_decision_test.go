package kernel

import (
	"context"
	"strings"
	"testing"

	"polis/internal/core"
	"polis/internal/taskvalidation"
)

func TestManagerReviewReportsInvalidDecision(t *testing.T) {
	const submission = `{"decision":"plan","instructions":"已核对补丁"}`
	ctx := context.Background()
	scope := Scope{company: "company"}
	review := Task{ID: "review", Mission: "mission", Owner: "emp-planning", FlowPhase: "review"}
	contract := supervisorContract()
	binding, err := taskvalidation.Bind(review.ID, review.Mission, &contract)
	if err != nil {
		t.Fatal(err)
	}
	if result := taskvalidation.DefaultRegistry().Validate(binding, submission); result.Status != taskvalidation.StatusPass {
		t.Fatalf("text acceptance = %s, want PASS", result.Status)
	}

	k := &Kernel{}
	tx := &managerSpecialistApprovalTx{impact: "approve", acceptance: "approve"}
	err = k.handleManagerSubmission(ctx, tx, scope, review, []byte(submission))
	if err == nil || tx.approved || tx.flowNote != "" {
		t.Fatalf("invalid decision must leave candidate pending, got err=%v approved=%t revision note=%q", err, tx.approved, tx.flowNote)
	}
	rejection, code := productDeliveryCodeRejection(wrapDeliveryError("publication", err))
	if code != core.Malformed {
		t.Fatalf("task_submit error = %s (%s), want %s", code, rejection.ReasonCode, core.Malformed)
	}
	if rejection.FailingField != "decision" || rejection.ExpectedPublicShape != "approve or revise" {
		t.Errorf("expected approve or revise on decision, got %+v", rejection)
	}
	for _, phrase := range []string{"Set decision to approve or revise in the workspace", "run workspace_check again", "submit with task_submit"} {
		if !strings.Contains(rejection.ActionableSummary, phrase) {
			t.Errorf("actionable summary %q is missing %q", rejection.ActionableSummary, phrase)
		}
	}

	control := &managerSpecialistApprovalTx{impact: "approve", acceptance: "approve"}
	approval := strings.Replace(submission, `"plan"`, `"approve"`, 1)
	if err := k.handleManagerSubmission(ctx, control, scope, review, []byte(approval)); err != nil || !control.approved {
		t.Fatalf("valid decision must approve candidate, got err=%v approved=%t", err, control.approved)
	}
}
