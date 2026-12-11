package main

import "testing"

// The surface cmd/polis hands to real product workers must carry both
// delegation tools.
func TestWorkerToolSurfaceOffersTaskRedirect(t *testing.T) {
	surface := productWorkerToolSurface()
	found := map[string]bool{}
	for _, raw := range surface.Tools {
		found[raw.(map[string]any)["name"].(string)] = true
	}
	if !found["polis_task_redirect"] || !found["polis_task_delegate"] || surface.ToolCount != 19 {
		t.Fatalf("worker tool surface offers %d tools, redirect=%t delegate=%t", surface.ToolCount, found["polis_task_redirect"], found["polis_task_delegate"])
	}
}
