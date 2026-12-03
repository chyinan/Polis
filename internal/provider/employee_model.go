package provider

import (
	"fmt"

	"polis/internal/organization"
)

func WithUnlimitedTools(runtime Runtime) Runtime {
	switch r := runtime.(type) {
	case *CodexRuntime:
		c := r.config
		c.ToolCallLimit = 0
		return NewCodexRuntime(c)
	case *OpenCodeRuntime:
		p := r.profile
		p.ToolCallLimit = 0
		return &OpenCodeRuntime{binary: r.binary, profile: p, surface: r.surface}
	}
	return runtime
}

func EmployeeRuntimeTransport(runtime Runtime) string {
	switch runtime.(type) {
	case *CodexRuntime:
		return "codex"
	case *OpenCodeRuntime:
		return "opencode"
	default:
		return ""
	}
}

// A fixed adapter has only its original CLI. The desktop also owns a Codex
// launch configuration and can start either CLI for an explicit selection.
func EmployeeRuntime(runtime Runtime, modelProfile string, localCodex *CodexRuntimeConfig) (Runtime, error) {
	selected, err := organization.ParseEmployeeModelProfile(modelProfile)
	if err != nil || selected.Provider == "" {
		return runtime, err
	}
	if localCodex == nil && selected.Provider != EmployeeRuntimeTransport(runtime) {
		return nil, fmt.Errorf("employee selected %s but this worker adapter does not run that provider", selected.Provider)
	}
	if selected.Provider == "codex" {
		var config CodexRuntimeConfig
		if installed, ok := runtime.(*CodexRuntime); ok {
			config = installed.config
		} else {
			config = *localCodex
			// An OpenCode effort is not a Codex default.
			config.Effort = ""
		}
		config.Model = selected.Model
		if selected.Effort != "" {
			config.Effort = selected.Effort
		}
		return NewCodexRuntime(config), nil
	}
	if installed, ok := runtime.(*OpenCodeRuntime); ok {
		profile := installed.profile
		profile.Model = selected.Model
		if selected.Effort != "" {
			profile.Effort = selected.Effort
		}
		profile.Profile = profile.Model + "/" + profile.Effort
		return &OpenCodeRuntime{binary: installed.binary, surface: installed.surface, profile: profile}, nil
	}
	effort := selected.Effort
	if effort == "" {
		effort = "default"
	}
	return NewOpenCodeRuntime(selected.Model, effort, localCodex.ToolCallLimit), nil
}
