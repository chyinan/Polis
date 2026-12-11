// pattern: Functional Core
package provider

import "polis/internal/codex"

// ProductToolSurfaceWithCommand is the redirect surface plus command_run. It
// is opt-in (see cmd/polis); the pinned base, delegation and redirect
// surfaces are unchanged.
func ProductToolSurfaceWithCommand() ToolSurface {
	return ToolSurfaceFromTools(codex.ProductEmployeeToolsWithCommand())
}
