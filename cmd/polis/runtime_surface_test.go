package main

import "testing"

// The runtime configuration cmd/polis builds for real workers must hand the
// delegation-enabled product surface to the provider.
func TestRuntimeConfigFromEnvironmentOffersTaskDelegate(t *testing.T) {
	config := codexRuntimeConfigFromEnvironment()
	found := false
	for _, raw := range config.ToolSurface.Tools {
		if raw.(map[string]any)["name"] == "polis_task_delegate" {
			found = true
		}
	}
	if !found || config.ToolSurface.ToolCount != 18 {
		t.Fatalf("worker runtime config offers %d tools, task_delegate present=%t", config.ToolSurface.ToolCount, found)
	}
}
