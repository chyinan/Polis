package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"polis/internal/codex"
)

func TestMaintenanceToolsAreReservedOnlyForAssignedRuntime(t *testing.T) {
	for _, production := range []Runtime{
		NewCodexRuntime(CodexRuntimeConfig{Model: "test", Effort: "low", ToolCallLimit: 16, TransportPolicy: codex.DefaultTransportPolicy()}),
		NewOpenCodeRuntime("local/test", "low", 16),
	} {
		r, err := MaintenanceRuntime(production, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		standard, repair := production.ToolSurface(), r.ToolSurface()
		if standard.ManifestDigest != ProductToolSurface().ManifestDigest || standard.ManifestDigest == repair.ManifestDigest ||
			r.ExecutionProfile().ToolSurfaceQualification == production.ExecutionProfile().ToolSurfaceQualification ||
			r.ExecutionProfile().TransportPolicy.TotalTurnDeadline <= production.ExecutionProfile().TransportPolicy.TotalTurnDeadline {
			t.Fatalf("maintenance worker shares its authorization or deadline with ordinary worker: %s", production.Mode())
		}
		standardNames, repairNames := map[string]bool{}, map[string]bool{}
		for _, tool := range standard.Tools {
			standardNames[tool.(map[string]any)["name"].(string)] = true
		}
		for _, tool := range repair.Tools {
			repairNames[tool.(map[string]any)["name"].(string)] = true
		}
		for _, name := range []string{"repository_list", "repository_read", "repository_edit", "repository_write", "repository_remove", "repository_diff", "repository_verify"} {
			if standardNames["polis_"+name] || !repairNames["polis_"+name] {
				t.Errorf("incorrect employee exposure for %s", name)
			}
		}
		if repairNames["polis_task_submit"] || !repairNames["polis_work_current"] || !standardNames["polis_task_submit"] {
			t.Fatalf("source review and ordinary delivery tool surfaces differ from their contracts")
		}
	}
}

func TestOpenCodeBridgeDispatchesOnlyRegisteredRepositoryTools(t *testing.T) {
	assigned, err := MaintenanceRuntime(NewOpenCodeRuntime("local/test", "low", 16), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		surface  ToolSurface
		assigned bool
	}{{ProductToolSurface(), false}, {assigned.ToolSurface(), true}} {
		bridge, err := serveOpenCodeTools(tc.surface, 16)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.server.Shutdown(context.Background())
		calls := 0
		bridge.setHandler(func(name, id string, raw json.RawMessage) (json.RawMessage, bool) {
			calls++
			if name != "repository_read" || !strings.Contains(string(raw), "go.mod") {
				t.Fatalf("unexpected call %s %s", name, raw)
			}
			return json.RawMessage(`{"data":"module polis"}`), false
		})
		req := mcpRequest{ID: json.RawMessage("1"), Params: json.RawMessage(`{"name":"repository_read","arguments":{"path":"go.mod"}}`)}
		_, err = bridge.call(req)
		if tc.assigned != (err == nil && calls == 1) || (!tc.assigned && (err == nil || calls != 0)) {
			t.Fatalf("assigned=%t calls=%d err=%v", tc.assigned, calls, err)
		}
	}
}

func TestMaintenanceSupervisorOnlyReceivesReadAccessToSource(t *testing.T) {
	runtime := WithUnlimitedTools(NewOpenCodeRuntime("local/test", "low", 16))
	for _, phase := range []string{"plan", "review"} {
		r, err := MaintenanceTaskRuntime(runtime, time.Minute, phase, true)
		if err != nil {
			t.Fatal(err)
		}
		if r.ExecutionProfile().ToolCallLimit != 0 {
			t.Fatal("lost company tool policy")
		}
		tools := map[string]bool{}
		for _, raw := range r.ToolSurface().Tools {
			tools[raw.(map[string]any)["name"].(string)] = true
		}
		for _, name := range []string{"repository_write", "repository_edit", "repository_remove", "repository_verify", "mcp_call"} {
			if tools["polis_"+name] {
				t.Errorf("%s received %s", phase, name)
			}
		}
		for _, name := range []string{"repository_list", "repository_search", "repository_read", "task_submit", "workspace_check"} {
			if !tools["polis_"+name] {
				t.Errorf("%s missing %s", phase, name)
			}
		}
		if tools["polis_evolution_no_change"] != (phase == "plan") || tools["polis_repository_evidence"] != (phase == "review") {
			t.Errorf("incorrect phase permissions for %s", phase)
		}
	}
}
