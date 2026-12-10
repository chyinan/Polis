package kernel

import (
	"context"
	"strings"
	"testing"
)

func TestMaintenanceReviseReplacesPreviousManagerFeedback(t *testing.T) {
	const original = "保留指派顺序。"
	const oldFeedback = "旧意见A"
	const newFeedback = "新意见B"
	cases := []struct {
		name      string
		workOrder string
		want      string
	}{
		{
			name:      "work order with previous feedback",
			workOrder: original + "\n\nLatest manager feedback: " + oldFeedback,
			want:      original + "\n\nLatest manager feedback: " + newFeedback,
		},
		{
			name:      "feedback only",
			workOrder: "Latest manager feedback: " + oldFeedback,
			want:      "Latest manager feedback: " + newFeedback,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := &maintenanceReviseTx{workOrder: tc.workOrder}
			review := Task{ID: "review", Mission: "mission", Owner: "emp-planning", FlowPhase: "review", FlowNote: "审核候选提交及验证结果。"}
			submission := []byte(`{"decision":"revise","instructions":"` + newFeedback + `"}`)
			if err := (&Kernel{}).handleManagerSubmission(context.Background(), tx, Scope{company: "company"}, review, submission); err != nil {
				t.Fatalf("return maintenance candidate: %v", err)
			}
			if tx.flowNote != tc.want {
				t.Fatalf("expected previous feedback to be replaced, got %q want %q", tx.flowNote, tc.want)
			}
			if strings.Contains(tx.flowNote, oldFeedback) || strings.Count(tx.flowNote, "Latest manager feedback: ") != 1 {
				t.Fatalf("expected exactly one latest feedback paragraph without superseded feedback, got %q", tx.flowNote)
			}
		})
	}
}
