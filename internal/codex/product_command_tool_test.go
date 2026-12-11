package codex

import "testing"

func commandToolNames(tools []any) map[string]map[string]any {
	names := map[string]map[string]any{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		names[tool["name"].(string)] = tool
	}
	return names
}

func TestProductSurfaceOffersCommandRun(t *testing.T) {
	offered := commandToolNames(ProductEmployeeToolsWithCommand())
	tool, ok := offered["polis_command_run"]
	if !ok {
		t.Fatal("the command surface does not offer polis_command_run")
	}
	schema := tool["inputSchema"].(map[string]any)
	required, _ := schema["required"].([]string)
	if len(required) != 1 || required[0] != "command" || schema["additionalProperties"] != false {
		t.Fatalf("command_run schema = %+v", schema)
	}
	if properties := schema["properties"].(map[string]any); len(properties) != 1 || properties["command"] == nil {
		t.Fatalf("command_run properties = %+v", properties)
	}
	for name := range commandToolNames(ProductEmployeeToolsWithRedirect()) {
		if _, ok := offered[name]; !ok {
			t.Fatalf("%s disappeared from the command surface", name)
		}
	}
}

func TestBaseProductToolsStaySeventeen(t *testing.T) {
	if n := len(ProductEmployeeTools()); n != 17 {
		t.Fatalf("base surface = %d tools, want 17", n)
	}
	if n := len(ProductEmployeeToolsWithDelegation()); n != 18 {
		t.Fatalf("delegation surface = %d tools, want 18", n)
	}
	if n := len(ProductEmployeeToolsWithRedirect()); n != 19 {
		t.Fatalf("redirect surface = %d tools, want 19", n)
	}
	if n := len(ProductEmployeeToolsWithCommand()); n != 20 {
		t.Fatalf("command surface = %d tools, want 20", n)
	}
	for _, tools := range [][]any{ProductEmployeeTools(), ProductEmployeeToolsWithDelegation(), ProductEmployeeToolsWithRedirect()} {
		if _, ok := commandToolNames(tools)["polis_command_run"]; ok {
			t.Fatal("a pinned surface must not contain command_run")
		}
	}
}
