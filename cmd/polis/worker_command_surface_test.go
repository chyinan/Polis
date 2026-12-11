package main

import "testing"

func TestWorkerToolSurfaceCommandRunIsOptIn(t *testing.T) {
	names := func() (map[string]bool, int) {
		surface := productWorkerToolSurface()
		found := map[string]bool{}
		for _, raw := range surface.Tools {
			found[raw.(map[string]any)["name"].(string)] = true
		}
		return found, surface.ToolCount
	}
	t.Setenv(productCommandRunEnv, "")
	if found, count := names(); found["polis_command_run"] || count != 19 {
		t.Fatalf("default surface: %d tools, command_run=%t", count, found["polis_command_run"])
	}
	t.Setenv(productCommandRunEnv, "1")
	if found, count := names(); !found["polis_command_run"] || !found["polis_task_redirect"] || count != 20 {
		t.Fatalf("opt-in surface: %d tools, command_run=%t", count, found["polis_command_run"])
	}
}
