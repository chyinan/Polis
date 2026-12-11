package provider

import "testing"

func commandSurfaceNames(surface ToolSurface) map[string]bool {
	names := map[string]bool{}
	for _, raw := range surface.Tools {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	return names
}

func TestProductToolSurfaceWithDelegationListsCommandRun(t *testing.T) {
	with := ProductToolSurfaceWithCommand()
	redirect := ProductToolSurfaceWithRedirect()
	if !commandSurfaceNames(with)["polis_command_run"] || with.ToolCount != redirect.ToolCount+1 || with.ManifestDigest == redirect.ManifestDigest {
		t.Fatalf("command surface: %d tools, digest changed=%t", with.ToolCount, with.ManifestDigest != redirect.ManifestDigest)
	}
	for _, pinned := range []ToolSurface{ProductToolSurface(), ProductToolSurfaceWithDelegation(), redirect} {
		if commandSurfaceNames(pinned)["polis_command_run"] {
			t.Fatal("a pinned surface must not offer command_run")
		}
	}
	if ProductToolSurface().ToolCount != 17 || ProductToolSurfaceWithDelegation().ToolCount != 18 || redirect.ToolCount != 19 {
		t.Fatal("the pinned surface sizes changed")
	}
}
