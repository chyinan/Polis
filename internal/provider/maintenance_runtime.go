package provider

import (
	"errors"
	"time"

	"polis/internal/codex"
)

const maintenanceToolSurfaceQualification = "polis-maintenance-tools@2"

// The selected session has a separate reservation and exact tool manifest.
// Ordinary workers keep the original runtime and its authorization.
func MaintenanceRuntime(runtime Runtime, verificationTimeout time.Duration) (Runtime, error) {
	return MaintenanceTaskRuntime(runtime, verificationTimeout, "", false)
}

func MaintenanceTaskRuntime(runtime Runtime, verificationTimeout time.Duration, phase string, exploration bool) (Runtime, error) {
	surface := ToolSurfaceFromTools(codex.MaintenanceTaskTools(phase, exploration))
	profile := runtime.ExecutionProfile()
	profile.Purpose = "repository-maintenance"
	profile.ExecutionEnvelope = surface.ManifestDigest
	profile.ToolSurfaceQualification = maintenanceToolSurfaceQualification
	// A baseline and candidate check can each use the configured timeout.
	profile.TransportPolicy.TotalTurnDeadline += 2 * verificationTimeout
	switch r := runtime.(type) {
	case *CodexRuntime:
		config := r.config
		config.ToolSurface = surface
		config.Purpose = profile.Purpose
		config.ExecutionEnvelope = profile.ExecutionEnvelope
		config.ToolSurfaceQualification = profile.ToolSurfaceQualification
		config.TransportPolicy = profile.TransportPolicy
		return NewCodexRuntime(config), nil
	case *OpenCodeRuntime:
		return &OpenCodeRuntime{binary: r.binary, profile: profile, surface: surface}, nil
	default:
		return nil, errors.New("repository maintenance requires a local Codex or OpenCode employee")
	}
}
