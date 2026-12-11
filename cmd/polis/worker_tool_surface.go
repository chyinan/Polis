package main

import "polis/internal/provider"

// productWorkerToolSurface is the tool surface real product employees are
// offered on every transport: the delegation surface plus task_redirect.
func productWorkerToolSurface() provider.ToolSurface {
	return provider.ProductToolSurfaceWithRedirect()
}
