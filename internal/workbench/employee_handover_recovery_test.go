package workbench

import "testing"

func TestEmployeeViewsOmitsUnrelatedPlanDuringReviewRecovery(t *testing.T) {
	rows := []employeeRow{
		{ID: "emp-planning", SessionID: "s-review", SessionState: "reconcile_required", SessionTask: "review-a"},
	}
	tasks := []taskRow{
		{ID: "plan-b", MissionID: "mission", Owner: "emp-planning", Kind: "compat", State: "ready", FlowPhase: "plan"},
		{ID: "review-a", MissionID: "mission", Owner: "emp-planning", Kind: "compat", State: "completed", FlowPhase: "review"},
	}

	employees, _, _ := employeeViews(rows, tasks, nil, "")
	employee := employees[0]
	if employee.CurrentTask != nil {
		t.Errorf("current task ID = %q, want no current task", employee.CurrentTask.ID)
	}
	if employee.SessionID == nil || *employee.SessionID != "s-review" {
		t.Error("expected session ID s-review to be preserved")
	}
	if employee.SessionState == nil || *employee.SessionState != "reconcile_required" {
		t.Error("expected session state reconcile_required to be preserved")
	}
}
