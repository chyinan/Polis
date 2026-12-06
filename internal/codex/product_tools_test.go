// pattern: Functional Core
package codex

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProductEmployeeToolsExposeGenericAuthorizedTaskSemantics(t *testing.T) {
	tools := ProductEmployeeTools()
	want := []string{
		"polis_instruction_reply", "polis_team_list", "polis_skills_list", "polis_skill_load", "polis_skill_reference", "polis_mcp_list", "polis_mcp_describe", "polis_mcp_call", "polis_peer_send", "polis_peer_receive",
		"polis_work_current",
		"polis_context_read",
		"polis_workspace_read",
		"polis_workspace_replace",
		"polis_workspace_check",
		"polis_work_checkpoint",
		"polis_task_submit",
	}
	if len(tools) != len(want) {
		t.Fatalf("tool count=%d, want %d", len(tools), len(want))
	}
	var encoded []byte
	seen := make(map[string]bool, len(tools))
	for i, raw := range tools {
		tool, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("tool %d has type %T", i, raw)
		}
		if name, _ := tool["name"].(string); name != want[i] || seen[name] {
			t.Fatalf("tool %d name=%q; want %q and no duplicates", i, name, want[i])
		} else {
			seen[name] = true
		}
		description, _ := tool["description"].(string)
		for _, forbidden := range []string{"formatter.go", "formatting-only", "pagination v3", "frozen checker", "probe evidence", "R0.3A"} {
			if strings.Contains(strings.ToLower(description), strings.ToLower(forbidden)) {
				t.Errorf("%s description contains task-specific term %q: %s", want[i], forbidden, description)
			}
		}
		if tool["name"] == "polis_workspace_read" && !strings.Contains(strings.ToLower(description), "current authorized task workspace") {
			t.Errorf("workspace_read description is not task-scoped: %s", description)
		}
		if tool["name"] == "polis_workspace_check" && !strings.Contains(strings.ToLower(description), "acceptance contract bound to this task") {
			t.Errorf("workspace_check description does not expose binding semantics: %s", description)
		}
	}
	encoded, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	var workspaceReplace map[string]any
	for _, raw := range tools {
		tool := raw.(map[string]any)
		if tool["name"] == "polis_workspace_replace" {
			workspaceReplace = tool
		}
	}
	schema := workspaceReplace["inputSchema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	if properties["expected_revision"] == nil || properties["expected_digest"] == nil || properties["content"] == nil {
		t.Fatalf("workspace_replace lacks digest+revision CAS contract: %s", encoded)
	}
	if properties["path"] != nil || strings.Contains(strings.ToLower(string(encoded)), "formatter.go") {
		t.Fatalf("product workspace is falsely modeled as a file tree: %s", encoded)
	}
}
