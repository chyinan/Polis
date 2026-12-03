package workbench

import "testing"

func TestEmployeeViewsUsesSessionBoundReviewTask(t *testing.T) {
	rows := []employeeRow{
		{ID: "emp-planning", SessionID: "session-review", SessionState: "active", SessionTask: "b-review"},
	}
	tasks := []taskRow{
		{ID: "a-plan", MissionID: "mission", Owner: "emp-planning", Kind: "compat", State: "ready", FlowPhase: "plan"},
		{ID: "b-review", MissionID: "mission", Owner: "emp-planning", Kind: "compat", State: "working", FlowPhase: "review"},
	}

	employees, _, _ := employeeViews(rows, tasks, nil, "")
	current := employees[0].CurrentTask
	if current == nil || current.Kind != "task" || current.ID != "b-review" || current.Label != "审核下属提交" {
		t.Errorf("active session current task = %+v, want task b-review labeled 审核下属提交", current)
	}

	rows[0].SessionState = "stopped"
	employees, _, _ = employeeViews(rows, tasks, nil, "")
	current = employees[0].CurrentTask
	if current == nil || current.Kind != "task" || current.ID != "a-plan" {
		t.Errorf("stopped session current task = %+v, want task a-plan", current)
	}
}
