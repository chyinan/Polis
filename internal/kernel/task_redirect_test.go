package kernel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"polis/internal/codex"
	"polis/internal/core"
)

func TestResolveDelegationRedirect(t *testing.T) {
	cases := []struct {
		name                                        string
		parentOwner, caller, phase, flowParent, pid string
		state, goal                                 string
		cancel                                      bool
		wantAction                                  redirectAction
		wantErr                                     error
	}{
		{"redirect ready child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", "Use the new API", false, redirectGoal, nil},
		{"redirect working child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "working", "Use the new API", false, redirectGoal, nil},
		{"redirect candidate child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "candidate", "Rework it", false, redirectGoal, nil},
		{"cancel child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "working", "", true, redirectCancel, nil},
		{"cancel ignores a valid goal", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", "why", true, redirectCancel, nil},
		{"caller is not the parent owner", "emp-backend", "emp-frontend", "assigned", "t-parent", "t-parent", "ready", "Use it", false, "", core.Denied},
		{"empty parent owner", "", "", "assigned", "t-parent", "t-parent", "ready", "Use it", false, "", core.Denied},
		{"child is not an assigned child", "emp-backend", "emp-backend", "work", "t-parent", "t-parent", "ready", "Use it", false, "", core.Denied},
		{"child of another parent", "emp-backend", "emp-backend", "assigned", "t-other", "t-parent", "ready", "Use it", false, "", core.Denied},
		{"child without a parent", "emp-backend", "emp-backend", "assigned", "", "t-parent", "ready", "Use it", false, "", core.Denied},
		{"completed child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "completed", "Use it", false, "", core.Conflict},
		{"cancelled child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "cancelled", "Use it", false, "", core.Conflict},
		{"cancelling a completed child", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "completed", "", true, "", core.Conflict},
		{"empty goal", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", "", false, "", core.Malformed},
		{"blank goal", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", " \n\t ", false, "", core.Malformed},
		{"goal at the limit", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", strings.Repeat("x", delegationRedirectGoalLimit), false, redirectGoal, nil},
		{"oversized goal", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", strings.Repeat("x", delegationRedirectGoalLimit+1), false, "", core.Malformed},
		{"oversized goal while cancelling", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "ready", strings.Repeat("x", delegationRedirectGoalLimit+1), true, "", core.Malformed},
		{"denied beats conflict", "emp-backend", "emp-frontend", "assigned", "t-parent", "t-parent", "completed", "Use it", false, "", core.Denied},
		{"conflict beats malformed", "emp-backend", "emp-backend", "assigned", "t-parent", "t-parent", "cancelled", "", false, "", core.Conflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			action, err := resolveDelegationRedirect(c.parentOwner, c.caller, c.phase, c.flowParent, c.pid, c.state, c.goal, c.cancel)
			if !errors.Is(err, c.wantErr) && err != c.wantErr {
				t.Fatalf("error = %v, want %v", err, c.wantErr)
			}
			if action != c.wantAction {
				t.Fatalf("action = %q, want %q", action, c.wantAction)
			}
		})
	}
}

// The redirect goal is folded with requirementChangeNote; the original goal
// must survive and the new goal must be visible.
func TestDelegationRedirectGoalIsFoldedIntoNote(t *testing.T) {
	note := requirementChangeNote("Build the settings page", "emp-backend", "Use the v2 API")
	if !strings.HasPrefix(note, "Build the settings page") || !strings.Contains(note, "Use the v2 API") || !strings.Contains(note, "emp-backend") {
		t.Fatalf("folded note = %q", note)
	}
}

func redirectToolNames(tools []any) map[string]map[string]any {
	names := map[string]map[string]any{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		names[tool["name"].(string)] = tool
	}
	return names
}

func TestTaskRedirectToolOffered(t *testing.T) {
	offered := redirectToolNames(codex.ProductEmployeeToolsWithRedirect())
	tool, ok := offered["polis_task_redirect"]
	if !ok {
		t.Fatal("the product employee surface with redirect does not offer polis_task_redirect")
	}
	schema := tool["inputSchema"].(map[string]any)
	required, _ := schema["required"].([]string)
	if len(required) != 1 || required[0] != "task_id" || schema["additionalProperties"] != false {
		t.Fatalf("task_redirect schema = %+v", schema)
	}
	properties := schema["properties"].(map[string]any)
	if len(properties) != 3 || properties["task_id"] == nil || properties["goal"] == nil || properties["cancel"] == nil {
		t.Fatalf("task_redirect properties = %+v", properties)
	}
	description, _ := tool["description"].(string)
	if !strings.Contains(description, "task_delegate") || !strings.Contains(description, "委派") {
		t.Fatalf("task_redirect description does not say it only acts on own delegations: %q", description)
	}
	// Every delegation-surface tool is still offered, and the pinned base and
	// delegation surfaces themselves are unchanged.
	for name := range redirectToolNames(codex.ProductEmployeeToolsWithDelegation()) {
		if _, ok := offered[name]; !ok {
			t.Fatalf("%s disappeared from the redirect surface", name)
		}
	}
	if _, ok := redirectToolNames(codex.ProductEmployeeTools())["polis_task_redirect"]; ok {
		t.Fatal("the pinned base surface must not contain task_redirect")
	}
	if _, ok := redirectToolNames(codex.ProductEmployeeToolsWithDelegation())["polis_task_redirect"]; ok {
		t.Fatal("the delegation surface must stay base plus task_delegate only")
	}
	// Maintenance engineers and plan/review supervisors never see it.
	for _, phase := range []string{"", "plan", "review"} {
		if _, ok := maintenanceToolNames(phase)["polis_task_redirect"]; ok {
			t.Fatalf("maintenance phase %q must not be offered task_redirect", phase)
		}
	}
}

func TestTaskRedirectDeniedForSupervisorAndNonProduct(t *testing.T) {
	args := []byte(`{"task_id":"t-child","goal":"Use the v2 API"}`)
	for _, phase := range []string{"plan", "review", ""} {
		employee := EmployeeTools{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{SupervisorPhase: phase}}
		if _, err := employee.call(context.Background(), "task_redirect", "redirect", args); err != core.Denied {
			t.Fatalf("maintenance phase %q task_redirect: %v", phase, err)
		}
	}
	for _, employee := range []EmployeeTools{{}, {ProductSurface: true, ReadOnly: true}} {
		if _, err := employee.call(context.Background(), "task_redirect", "redirect", args); err != core.Denied {
			t.Fatalf("non-product task_redirect: %v", err)
		}
	}
}
