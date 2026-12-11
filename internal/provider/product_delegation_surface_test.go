package provider

import (
	"testing"
	"time"
)

func surfaceToolNames(surface ToolSurface) map[string]bool {
	names := map[string]bool{}
	for _, raw := range surface.Tools {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	return names
}

// TestProductRuntimeDefaultSurfaceOffersTaskDelegate asserts on the surfaces the
// product runtimes constructed by cmd/polis actually hand to employees, not on
// a standalone helper.
func TestProductRuntimeDefaultSurfaceOffersTaskDelegate(t *testing.T) {
	base := ProductToolSurface()
	baseNames := surfaceToolNames(base)
	if baseNames["polis_task_delegate"] || base.ToolCount != 17 {
		t.Fatalf("the pinned base product contract changed: %d tools", base.ToolCount)
	}
	want := ProductToolSurfaceWithDelegation()
	for name, runtime := range map[string]Runtime{
		"opencode": NewProductOpenCodeRuntime("local/test", "low", 16),
		"fake":     NewProductFakeRuntime(FakeRuntimeConfig{}),
		"codex":    NewCodexRuntime(CodexRuntimeConfig{ToolSurface: ProductToolSurfaceWithDelegation()}),
	} {
		surface := runtime.ToolSurface()
		names := surfaceToolNames(surface)
		if !names["polis_task_delegate"] {
			t.Fatalf("%s runtime does not offer polis_task_delegate", name)
		}
		for existing := range baseNames {
			if !names[existing] {
				t.Fatalf("%s runtime lost %s", name, existing)
			}
		}
		if surface.ToolCount != base.ToolCount+1 || surface.ManifestDigest != want.ManifestDigest || surface.AggregateSchemaDigest != want.AggregateSchemaDigest || surface.AggregateSchemaBytes != want.AggregateSchemaBytes || surface.ManifestDigest == base.ManifestDigest {
			t.Fatalf("%s runtime surface metadata does not match the delegation surface: %+v", name, surface)
		}
	}
	opencode := NewProductOpenCodeRuntime("local/test", "low", 16)
	if opencode.ExecutionProfile().ExecutionEnvelope != opencode.ToolSurface().ManifestDigest {
		t.Fatal("opencode execution envelope does not match the delegated surface")
	}
}

func TestMaintenanceAndSupervisorSurfacesOmitTaskDelegate(t *testing.T) {
	production := NewProductOpenCodeRuntime("local/test", "low", 16)
	engineer, err := MaintenanceRuntime(production, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if surfaceToolNames(engineer.ToolSurface())["polis_task_delegate"] {
		t.Fatal("maintenance engineer surface offers task_delegate")
	}
	for _, phase := range []string{"plan", "review"} {
		supervisor, err := MaintenanceTaskRuntime(WithUnlimitedTools(production), time.Minute, phase, true)
		if err != nil {
			t.Fatal(err)
		}
		if surfaceToolNames(supervisor.ToolSurface())["polis_task_delegate"] {
			t.Fatalf("%s supervisor surface offers task_delegate", phase)
		}
	}
}
