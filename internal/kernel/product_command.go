// Rules for command_run: a working product employee runs one read-only
// diagnostic command from the runner allowlist in a throwaway directory.
package kernel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"polis/internal/core"
	"polis/internal/runner"
)

const (
	productCommandTimeout     = 30 * time.Second
	productCommandOutputLimit = 64 << 10
)

// productCommandArgv decodes the arguments and returns the exact argv to run.
// A policy refusal is returned as *runner.PolicyError; a malformed request as
// core.Malformed. It performs no I/O.
func productCommandArgv(raw []byte) ([]string, error) {
	var args struct {
		Command []string `json:"command"`
	}
	if err := decodeRepositoryArguments(raw, &args); err != nil {
		return nil, err
	}
	if len(args.Command) == 0 || len(args.Command) > 32 {
		return nil, core.Malformed
	}
	argv, err := runner.DefaultCommandPolicy().Command(args.Command)
	if err != nil {
		return nil, err
	}
	return argv, nil
}

// productCommandAllowed reports whether the caller may run commands. Plan and
// review supervisors and maintenance engineers never do.
func productCommandAllowed(phase string, maintenance bool) bool {
	return !maintenance && phase != "plan" && phase != "review"
}

func (t EmployeeTools) callProductCommand(ctx context.Context, raw []byte) (ToolResult, error) {
	if !t.ProductSurface || t.ReadOnly || !productCommandAllowed(t.Phase, t.Maintenance != nil) {
		return ToolResult{}, core.Denied
	}
	// A refused command never reaches the workspace or a process.
	argv, err := productCommandArgv(raw)
	if err != nil {
		var refusal *runner.PolicyError
		if errors.As(err, &refusal) {
			return ToolResult{Error: "COMMAND_REFUSED", Detail: refusal.Code}, nil
		}
		return ToolResult{}, err
	}
	h, err := t.Kernel.Handover(ctx, t.Binding)
	if err != nil {
		return ToolResult{}, err
	}
	dir, err := os.MkdirTemp("", "polis-command-")
	if err != nil {
		return ToolResult{}, err
	}
	defer os.RemoveAll(dir)
	if err = os.WriteFile(filepath.Join(dir, "workspace.txt"), []byte(h.Workspace.Content), 0o600); err != nil {
		return ToolResult{}, err
	}
	result, err := runner.RunInDir(ctx, dir, argv, productCommandTimeout, productCommandOutputLimit)
	if err != nil {
		if ctx.Err() != nil {
			return ToolResult{}, ctx.Err()
		}
		return ToolResult{Error: "COMMAND_FAILED", Detail: err.Error()}, nil
	}
	return ToolResult{Data: result}, nil
}
