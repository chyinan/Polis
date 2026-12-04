package workbench

import "testing"

func TestActivityDistinguishesAcceptanceAssignmentFromApproval(t *testing.T) {
	tests := []struct {
		row       eventRow
		kind      string
		tone      string
		subjectID string
	}{
		{
			row: eventRow{
				Sequence: 1,
				Kind:     "task.handoff.acceptance",
				Payload:  `{"id":"acceptance-task","source_task":"source-task","employee":"reviewer"}`,
			},
			kind:      "workspace_updated",
			tone:      "info",
			subjectID: "acceptance-task",
		},
		{
			row: eventRow{
				Sequence: 2,
				Kind:     "task.handoff.approve",
				Payload:  `{"id":"manager-task","source_task":"source-task","manager":"manager","employee":"author","instructions":"Approved"}`,
			},
			kind:      "acceptance_passed",
			tone:      "success",
			subjectID: "manager-task",
		},
		{
			row: eventRow{
				Sequence: 3,
				Kind:     "task.handoff.revise",
				Payload:  `{"id":"revision-task","source_task":"source-task","manager":"manager","employee":"author","instructions":"Revise"}`,
			},
			kind:      "workspace_updated",
			tone:      "info",
			subjectID: "revision-task",
		},
	}

	for _, tt := range tests {
		t.Run(tt.row.Kind, func(t *testing.T) {
			got := eventView("company", tt.row, "2026-12-04T00:00:00Z")
			if got.Kind != tt.kind || got.Tone != tt.tone {
				t.Errorf("Kind/Tone = %s/%s, want %s/%s", got.Kind, got.Tone, tt.kind, tt.tone)
			}
			if got.Metadata["runtimeKind"] != tt.row.Kind {
				t.Errorf("runtimeKind = %q, want %q", got.Metadata["runtimeKind"], tt.row.Kind)
			}
			if got.Subject.ID != tt.subjectID {
				t.Errorf("Subject.ID = %q, want %q", got.Subject.ID, tt.subjectID)
			}
		})
	}
}
