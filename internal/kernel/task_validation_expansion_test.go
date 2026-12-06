package kernel

import (
	"slices"
	"strings"
	"testing"

	"polis/internal/core"
	"polis/internal/taskvalidation"
)

func TestProductTaskValidatesExpandedAcceptanceText(t *testing.T) {
	const taskID = "0123456789abcdef0123456789abcdef"
	const missionID = "mission"
	const placeholder = "{{task_id}}"

	prefix := strings.Repeat("验", 160) + " "
	var totalTemplates, totalExpanded []string
	for _, letter := range "abcde" {
		prefix := strings.Repeat(string(letter), 378)
		totalTemplates = append(totalTemplates, prefix+placeholder)
		totalExpanded = append(totalExpanded, prefix+taskID)
	}
	cases := []struct {
		name      string
		templates []string
		expanded  []string
	}{
		{"item limit", []string{prefix + placeholder}, []string{prefix + taskID}},
		{"total limit", totalTemplates, totalExpanded},
	}

	registry := taskvalidation.DefaultRegistry()
	for _, tc := range cases {
		contract := taskvalidation.AcceptanceContract{
			Revision:     taskvalidation.AcceptanceContractRevision,
			RequiredText: tc.templates,
		}
		binding, err := taskvalidation.Bind(taskID, missionID, &contract)
		if err != nil {
			t.Fatalf("%s: bind valid template: %v", tc.name, err)
		}
		if !slices.Equal(binding.Contract.RequiredText, tc.expanded) {
			t.Fatalf("%s: frozen criteria = %q, want %q", tc.name, binding.Contract.RequiredText, tc.expanded)
		}
		task := Task{ID: taskID, Mission: missionID, Kind: core.TaskKindCompat, Owner: core.EmployeeBackendID, ValidationBinding: binding}
		if !task.HasValidProductValidationBinding() {
			t.Errorf("%s: task rejected its frozen validation binding", tc.name)
		}
		if result := registry.Validate(binding, strings.Join(tc.expanded, "\n")); result.Status != taskvalidation.StatusPass {
			t.Errorf("%s: complete workspace = %s / %s, want PASS", tc.name, result.Status, result.ReasonCode)
		}
		contract.RequiredText = tc.expanded
		if _, err := taskvalidation.Bind(taskID, missionID, &contract); err == nil {
			t.Errorf("%s: expanded text accepted as Mission input", tc.name)
		}
		if len(tc.expanded) == 1 {
			result := registry.Validate(binding, tc.templates[0])
			if result.Status != taskvalidation.StatusFail || result.ReasonCode != "required_text_missing" ||
				len(result.Findings) != 1 || result.Findings[0].RequiredText != tc.expanded[0] {
				t.Errorf("template-only workspace = %+v, want one missing finding for %q", result, tc.expanded[0])
			}
		}
	}
}
