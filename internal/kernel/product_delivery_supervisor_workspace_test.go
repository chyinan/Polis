package kernel

import (
	"context"
	"strings"
	"testing"

	"polis/internal/core"
	"polis/internal/taskvalidation"
)

func TestTaskSubmitReportsMalformedSupervisorDecisionWorkspace(t *testing.T) {
	task := Task{ID: "plan-task", Mission: "mission", FlowPhase: "plan"}
	contract := supervisorContract()
	binding, err := taskvalidation.Bind(task.ID, task.Mission, &contract)
	if err != nil {
		t.Fatal(err)
	}
	registry := taskvalidation.DefaultRegistry()
	k := &Kernel{}

	for _, tc := range []struct {
		name    string
		content string
		field   string
		fix     string
	}{
		{"blank instructions", `{"decision":"plan","instructions":"   "}`, "instructions", "non-blank instructions"},
		{"non-JSON workspace", "decision=plan instructions=continue", "workspace", "JSON decision object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if result := registry.Validate(binding, tc.content); result.Status != taskvalidation.StatusPass {
				t.Fatalf("text acceptance = %s, want PASS", result.Status)
			}

			err := k.handleManagerSubmission(context.Background(), nil, Scope{}, task, []byte(tc.content))
			if err == nil {
				t.Fatal("expected workspace rejection")
			}
			rejection, code := productDeliveryCodeRejection(wrapDeliveryError("publication", err))
			if code != core.Malformed {
				t.Fatalf("task_submit error = %s (%s), want %s", code, rejection.ReasonCode, core.Malformed)
			}
			if rejection.FailingField != tc.field {
				t.Errorf("failing_field = %q, want %q", rejection.FailingField, tc.field)
			}
			for _, phrase := range []string{tc.fix, "workspace", "run workspace_check again"} {
				if !strings.Contains(rejection.ActionableSummary, phrase) {
					t.Errorf("actionable summary %q is missing %q", rejection.ActionableSummary, phrase)
				}
			}
		})
	}
}
