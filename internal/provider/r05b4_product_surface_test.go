// pattern: Imperative Shell
package provider

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCurrentProductRuntimeSurfaceRegistersMissionTools(t *testing.T) {
	wantNames := []string{
		"polis_instruction_reply", "polis_team_list", "polis_skills_list", "polis_skill_load", "polis_skill_reference", "polis_mcp_list", "polis_mcp_describe", "polis_mcp_call", "polis_peer_send", "polis_peer_receive",
		"polis_work_current",
		"polis_context_read",
		"polis_workspace_read",
		"polis_workspace_replace",
		"polis_workspace_check",
		"polis_work_checkpoint",
		"polis_task_submit",
	}

	productionRuntime := NewCodexRuntime(CodexRuntimeConfig{ToolSurface: ProductToolSurface()})
	surface := productionRuntime.ToolSurface()
	if again := ProductToolSurface(); !reflect.DeepEqual(surface, again) {
		t.Fatal("product runtime surface materialization is not deterministic")
	}
	if len(surface.Tools) != len(wantNames) {
		t.Fatalf("registered tools=%d want=%d", len(surface.Tools), len(wantNames))
	}
	for index, value := range surface.Tools {
		tool, ok := value.(map[string]any)
		if !ok || tool["name"] != wantNames[index] {
			t.Fatalf("tool %d=%v want name %s", index+1, tool, wantNames[index])
		}
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		definition := strings.ToLower(string(raw))
		for _, forbidden := range []string{"formatter.go", "formatting-only", "pagination", "frozen probe", "smoke-specific", "non-empty fake acceptance"} {
			if strings.Contains(definition, forbidden) {
				t.Fatalf("tool %s contains stale/smoke-specific semantics %q: %s", wantNames[index], forbidden, raw)
			}
		}
		t.Logf("product_tool=%s exact=%s", wantNames[index], raw)
	}
}
