package kernel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"polis/internal/codex"
	"polis/internal/core"
	"polis/internal/taskvalidation"
)

func TestResolveDelegationRules(t *testing.T) {
	candidates := []delegateCandidate{
		{ID: "emp-backend", Enabled: true},
		{ID: "emp-frontend", Enabled: true},
		{ID: "emp-idle", Enabled: true, Standby: true},
		{ID: "emp-off", Enabled: false},
	}
	cases := []struct {
		name      string
		recipient string
		goal      string
		children  int
		wantID    string
		wantErr   error
	}{
		{"success", "emp-frontend", "Build the settings page", 0, "emp-frontend", nil},
		{"empty goal", "emp-frontend", "   \n\t ", 0, "", core.Malformed},
		{"oversized goal", "emp-frontend", strings.Repeat("x", core.MaxContent+1), 0, "", core.Malformed},
		{"empty recipient", "", "Build it", 0, "", core.Malformed},
		{"self delegation", "emp-backend", "Build it", 0, "", core.Malformed},
		{"broadcast", "*", "Build it", 0, "", core.Malformed},
		{"unknown recipient", "emp-ghost", "Build it", 0, "", core.OutOfScope},
		{"standby recipient", "emp-idle", "Build it", 0, "", core.OutOfScope},
		{"disabled recipient", "emp-off", "Build it", 0, "", core.OutOfScope},
		{"over the child limit", "emp-frontend", "Build it", delegateChildLimit, "", core.Conflict},
		{"malformed beats limit", "emp-backend", "Build it", delegateChildLimit, "", core.Malformed},
		{"unreachable beats limit", "emp-ghost", "Build it", delegateChildLimit, "", core.OutOfScope},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			target, err := resolveDelegation(candidates, "emp-backend", c.recipient, c.goal, c.children)
			if !errors.Is(err, c.wantErr) && err != c.wantErr {
				t.Fatalf("error = %v, want %v", err, c.wantErr)
			}
			if target.ID != c.wantID {
				t.Fatalf("target = %q, want %q", target.ID, c.wantID)
			}
		})
	}
}

func TestDelegateContractAndPhases(t *testing.T) {
	mission := &taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{"done"}}
	if got := delegateContract(mission, "anything"); len(got.RequiredText) != 1 || got.RequiredText[0] != "done" {
		t.Fatalf("mission contract not reused: %+v", got)
	}
	got := delegateContract(nil, "  First line {{task_id}}\nsecond line")
	if err := taskvalidation.ValidateContract(&got); err != nil {
		t.Fatalf("fallback contract invalid: %v", err)
	}
	if len(got.RequiredText) != 1 || strings.Contains(got.RequiredText[0], "second") || strings.Contains(got.RequiredText[0], "\n") {
		t.Fatalf("fallback contract must use only the first line: %+v", got)
	}
	for _, phase := range []string{"", "work", "assigned", "revision"} {
		if !delegatingPhase(phase) {
			t.Fatalf("phase %q should delegate", phase)
		}
	}
	for _, phase := range []string{"plan", "review", "impact", "acceptance", "awaiting_plan"} {
		if delegatingPhase(phase) {
			t.Fatalf("phase %q must not delegate", phase)
		}
	}
}

func TestTaskDelegateIsProductTool(t *testing.T) {
	var found map[string]any
	product := map[string]bool{}
	for _, raw := range codex.ProductEmployeeToolsWithDelegation() {
		tool := raw.(map[string]any)
		product[tool["name"].(string)] = true
		if tool["name"] == "polis_task_delegate" {
			found = tool
		}
	}
	if found == nil {
		t.Fatal("ProductEmployeeTools does not offer polis_task_delegate")
	}
	schema := found["inputSchema"].(map[string]any)
	required, _ := schema["required"].([]string)
	if len(required) != 2 || required[0] != "goal" || required[1] != "recipient" || schema["additionalProperties"] != false {
		t.Fatalf("task_delegate schema = %+v", schema)
	}
	properties := schema["properties"].(map[string]any)
	if len(properties) != 2 || properties["goal"] == nil || properties["recipient"] == nil {
		t.Fatalf("task_delegate properties = %+v", properties)
	}
	// The existing product tools are all still offered.
	for _, name := range []string{"polis_peer_send", "polis_peer_receive", "polis_team_list", "polis_work_current", "polis_workspace_check", "polis_task_submit", "polis_mcp_call"} {
		if !product[name] {
			t.Fatalf("%s disappeared from the product surface", name)
		}
	}
	for _, phase := range []string{"", "plan", "review"} {
		if _, offered := maintenanceToolNames(phase)["polis_task_delegate"]; offered {
			t.Fatalf("maintenance phase %q must not be offered task_delegate", phase)
		}
	}
	if _, ok := maintenanceToolNames("")["polis_repository_verify"]; !ok {
		t.Fatal("the engineer surface lost repository_verify")
	}
}

func TestTaskDelegateDeniedForSupervisorAndMaintenance(t *testing.T) {
	args := []byte(`{"recipient":"emp-frontend","goal":"Build it"}`)
	for _, phase := range []string{"plan", "review", ""} {
		employee := EmployeeTools{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{SupervisorPhase: phase}}
		if _, err := employee.call(context.Background(), "task_delegate", "delegate", args); err != core.Denied {
			t.Fatalf("maintenance phase %q task_delegate: %v", phase, err)
		}
	}
	// Surfaces without product authority are refused as well.
	for _, employee := range []EmployeeTools{{}, {ProductSurface: true, ReadOnly: true}} {
		if _, err := employee.call(context.Background(), "task_delegate", "delegate", args); err != core.Denied {
			t.Fatalf("non-product task_delegate: %v", err)
		}
	}
}
