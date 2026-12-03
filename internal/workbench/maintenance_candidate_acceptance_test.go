package workbench

import "testing"

func TestTaskViewShowsPendingAcceptanceForMaintenanceCandidate(t *testing.T) {
	row := taskRow{ID: "repair-1", Owner: "emp-backend", Kind: "compat", FlowPhase: "assigned", State: "candidate"}
	view := taskView(row, nil, nil, nil, nil)
	if view.State != "candidate" {
		t.Errorf("State = %q, want candidate", view.State)
	}
	if view.Acceptance != "candidate" {
		t.Errorf("Acceptance = %q, want candidate", view.Acceptance)
	}

	working := row
	working.State = "working"
	failedArtifacts := []artifactRow{{TaskID: row.ID, Verdict: "failed"}}

	for _, tt := range []struct {
		name      string
		row       taskRow
		artifacts []artifactRow
		reviews   map[string]string
		want      string
	}{
		{name: "unrelated artifact", row: row, artifacts: []artifactRow{{TaskID: "other-task", Verdict: "failed"}}, want: "candidate"},
		{name: "working without evidence", row: working, want: "not_started"},
		{name: "failed artifact", row: row, artifacts: failedArtifacts, want: "failed"},
		{name: "explicit review takes precedence", row: row, artifacts: failedArtifacts, reviews: map[string]string{row.ID: "passed"}, want: "passed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := taskView(tt.row, nil, nil, tt.artifacts, tt.reviews).Acceptance; got != tt.want {
				t.Errorf("Acceptance = %q, want %q", got, tt.want)
			}
		})
	}
}
