package kernel

import (
	"context"
	"testing"

	"polis/internal/codex"
	"polis/internal/core"
)

func maintenanceToolNames(phase string) map[string]map[string]any {
	names := map[string]map[string]any{}
	for _, raw := range codex.MaintenanceTaskTools(phase, false) {
		tool := raw.(map[string]any)
		names[tool["name"].(string)] = tool
	}
	return names
}

func TestRepositoryExecIsRegisteredMaintenanceTool(t *testing.T) {
	if !isMaintenanceTool("repository_exec") {
		t.Fatal("repository_exec must be dispatched as a maintenance tool")
	}
	engineer := maintenanceToolNames("")
	tool, ok := engineer["polis_repository_exec"]
	if !ok {
		t.Fatal("the engineer tool surface does not offer repository_exec")
	}
	schema := tool["inputSchema"].(map[string]any)
	required, _ := schema["required"].([]string)
	if len(required) != 1 || required[0] != "command" || schema["additionalProperties"] != false {
		t.Fatalf("repository_exec schema = %+v", schema)
	}
	for _, phase := range []string{"plan", "review"} {
		if _, offered := maintenanceToolNames(phase)["polis_repository_exec"]; offered {
			t.Fatalf("%s phase must not be offered repository_exec", phase)
		}
	}
	// The existing surface is unchanged.
	for _, name := range []string{"polis_repository_read", "polis_repository_write", "polis_repository_verify"} {
		if _, ok := engineer[name]; !ok {
			t.Fatalf("%s disappeared from the engineer surface", name)
		}
	}
}

func TestRepositoryExecDeniedForSupervisor(t *testing.T) {
	for _, phase := range []string{"plan", "review"} {
		employee := EmployeeTools{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{SupervisorPhase: phase}}
		if _, err := employee.call(context.Background(), "repository_exec", "exec", []byte(`{"command":["git","status"]}`)); err != core.Denied {
			t.Fatalf("%s supervisor repository_exec: %v", phase, err)
		}
	}
	// An ordinary employee without a maintenance case is refused as well.
	ordinary := EmployeeTools{ProductSurface: true}
	if _, err := ordinary.call(context.Background(), "repository_exec", "exec", []byte(`{"command":["git","status"]}`)); err != core.Denied {
		t.Fatalf("ordinary employee repository_exec: %v", err)
	}
}
