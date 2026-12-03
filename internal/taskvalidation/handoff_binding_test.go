package taskvalidation

import "testing"

func TestHandoffBindingCollidingMissionCriterion(t *testing.T) {
	binding, err := Bind("task-b", "mission-a", &AcceptanceContract{
		Revision:     AcceptanceContractRevision,
		RequiredText: []string{"{{mission_id}}", "mission-a"},
	})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}

	registry := DefaultRegistry()
	result := registry.Validate(binding, "Handoff for mission-a")
	if result.Status != StatusPass {
		t.Fatalf("workspace with mission criterion: got %s (%s), want %s", result.Status, result.ReasonCode, StatusPass)
	}

	result = registry.Validate(binding, "Handoff notes")
	if result.Status != StatusFail {
		t.Fatalf("workspace without mission criterion: got %s (%s), want %s", result.Status, result.ReasonCode, StatusFail)
	}
	if len(result.Findings) != 1 || result.Findings[0].Code != "required_text_missing" || result.Findings[0].RequiredText != "mission-a" {
		t.Fatalf("got findings %+v, want one missing mission-a criterion", result.Findings)
	}
}
