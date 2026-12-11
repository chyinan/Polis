package main

import (
	"os"

	"polis/internal/provider"
)

// productCommandRunEnv opts real workers in to polis_command_run.
const productCommandRunEnv = "POLIS_PRODUCT_COMMAND_RUN"

// productWorkerToolSurface is the tool surface real product employees are
// offered on every transport: the delegation surface plus task_redirect, and
// polis_command_run only when POLIS_PRODUCT_COMMAND_RUN=1.
func productWorkerToolSurface() provider.ToolSurface {
	if os.Getenv(productCommandRunEnv) == "1" {
		return provider.ProductToolSurfaceWithCommand()
	}
	return provider.ProductToolSurfaceWithRedirect()
}
