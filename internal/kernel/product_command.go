// Rules for command_run: a working product employee runs one read-only
// diagnostic command from the runner allowlist. It runs in the trusted
// CommandRoot source directory when the adapter bound one, otherwise in a
// throwaway directory.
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

	productCommandKindRepository = "repository"
	productCommandKindWorkspace  = "workspace"
	productCommandNoSourceNote   = "当前任务未绑定源码目录，git/go 命令不可用"
)

// productCommandResult is the command outcome plus where it ran.
type productCommandResult struct {
	runner.ExecResult
	DirKind string `json:"dir_kind"`
}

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

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// productCommandDir chooses the directory a command runs in: the source
// directory when it is a readable directory holding .git or go.mod, otherwise
// the scratch directory.
func productCommandDir(source, scratch string) (string, string) {
	if source != "" {
		if info, err := os.Stat(source); err == nil && info.IsDir() {
			if pathExists(filepath.Join(source, ".git")) || pathExists(filepath.Join(source, "go.mod")) {
				return source, productCommandKindRepository
			}
		}
	}
	return scratch, productCommandKindWorkspace
}

func runProductCommand(ctx context.Context, dir, kind string, argv []string) (ToolResult, error) {
	result, err := runner.RunInDir(ctx, dir, argv, productCommandTimeout, productCommandOutputLimit)
	if err != nil {
		if ctx.Err() != nil {
			return ToolResult{}, ctx.Err()
		}
		return ToolResult{Error: "COMMAND_FAILED", Detail: err.Error()}, nil
	}
	out := ToolResult{Data: productCommandResult{ExecResult: result, DirKind: kind}}
	if kind == productCommandKindWorkspace && result.ExitCode != 0 {
		out.Detail = productCommandNoSourceNote
	}
	return out, nil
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
	// CommandRoot is set by the trusted adapter; it needs no workspace read.
	if dir, kind := productCommandDir(t.CommandRoot, ""); kind == productCommandKindRepository {
		return runProductCommand(ctx, dir, kind, argv)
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
	return runProductCommand(ctx, dir, productCommandKindWorkspace, argv)
}
