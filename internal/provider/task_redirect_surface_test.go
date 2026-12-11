package provider

import (
	"testing"
	"time"
)

// The product worker runtimes must really hand polis_task_redirect to
// employees, while maintenance engineers and plan/review supervisors never see
// it.
func TestRuntimeToolSurfaceOffersTaskRedirect(t *testing.T) {
	baseNames := surfaceToolNames(ProductToolSurface())
	if baseNames["polis_task_redirect"] || baseNames["polis_task_delegate"] {
		t.Fatal("the pinned base product contract must not contain delegation tools")
	}
	for name, runtime := range map[string]Runtime{
		"opencode": NewProductOpenCodeRedirectRuntime("local/test", "low", 16),
		"fake":     NewProductFakeRedirectRuntime(FakeRuntimeConfig{}),
		"codex":    NewCodexRuntime(CodexRuntimeConfig{ToolSurface: ProductToolSurfaceWithRedirect()}),
	} {
		names := surfaceToolNames(runtime.ToolSurface())
		if !names["polis_task_redirect"] || !names["polis_task_delegate"] {
			t.Fatalf("%s runtime does not offer polis_task_delegate and polis_task_redirect", name)
		}
		for existing := range baseNames {
			if !names[existing] {
				t.Fatalf("%s runtime lost %s", name, existing)
			}
		}
	}
	production := NewProductOpenCodeRedirectRuntime("local/test", "low", 16)
	engineer, err := MaintenanceRuntime(production, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if surfaceToolNames(engineer.ToolSurface())["polis_task_redirect"] {
		t.Fatal("maintenance engineer surface offers task_redirect")
	}
	for _, phase := range []string{"plan", "review"} {
		supervisor, err := MaintenanceTaskRuntime(WithUnlimitedTools(production), time.Minute, phase, true)
		if err != nil {
			t.Fatal(err)
		}
		if surfaceToolNames(supervisor.ToolSurface())["polis_task_redirect"] {
			t.Fatalf("%s supervisor surface offers task_redirect", phase)
		}
	}
}
