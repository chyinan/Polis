package workbench

import "testing"

func TestTaskViewAcceptanceIsIndependentOfArtifactOrder(t *testing.T) {
	candidate := taskRow{ID: "repair-1", Owner: "emp-backend", Kind: "compat", FlowPhase: "assigned", State: "candidate"}
	completed := candidate
	completed.State = "completed"

	reversed := func(items []artifactRow) []artifactRow {
		out := make([]artifactRow, len(items))
		for i, item := range items {
			out[len(items)-1-i] = item
		}
		return out
	}

	for _, tt := range []struct {
		name      string
		row       taskRow
		artifacts []artifactRow
		want      string
	}{
		{
			name: "resubmitted candidate with older failed artifact",
			row:  candidate,
			artifacts: []artifactRow{
				{ID: "a-new", TaskID: candidate.ID, Verdict: ""},
				{ID: "z-old", TaskID: candidate.ID, Verdict: "failed"},
			},
			want: "candidate",
		},
		{
			name: "completed task with passed and failed artifacts",
			row:  completed,
			artifacts: []artifactRow{
				{ID: "a", TaskID: completed.ID, Verdict: "passed"},
				{ID: "b", TaskID: completed.ID, Verdict: "failed"},
			},
			want: "passed",
		},
		{
			name: "only failed and invalidated artifacts",
			row:  candidate,
			artifacts: []artifactRow{
				{ID: "a", TaskID: candidate.ID, Verdict: "failed"},
				{ID: "b", TaskID: candidate.ID, Verdict: "invalidated"},
			},
			want: "failed",
		},
		{
			name: "other task passed artifact is ignored",
			row:  candidate,
			artifacts: []artifactRow{
				{ID: "a", TaskID: "other-task", Verdict: "passed"},
				{ID: "b", TaskID: candidate.ID, Verdict: "failed"},
			},
			want: "failed",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for label, artifacts := range map[string][]artifactRow{"forward": tt.artifacts, "reversed": reversed(tt.artifacts)} {
				if got := taskView(tt.row, nil, nil, artifacts, nil).Acceptance; got != tt.want {
					t.Errorf("%s order: Acceptance = %q, want %q", label, got, tt.want)
				}
			}
		})
	}
}
