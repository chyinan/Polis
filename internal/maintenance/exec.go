package maintenance

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ExecResult is the bounded outcome of an exploratory command.
type ExecResult struct {
	Commit   string `json:"commit"`
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
}

// ValidateExecCommand bounds an argv; it is executed directly, never through a host shell.
func ValidateExecCommand(argv []string) error {
	if len(argv) == 0 || len(argv) > 32 || argv[0] == "" || strings.HasPrefix(argv[0], "-") {
		return errors.New("command must be 1-32 arguments starting with a program name")
	}
	for _, a := range argv {
		if len(a) > 1024 || strings.ContainsRune(a, 0) {
			return errors.New("each argument must be at most 1024 bytes without NUL")
		}
	}
	return nil
}

// Exec freezes the workspace and runs argv against that snapshot in the same
// offline, read-only, unprivileged verifier container. The workspace and host
// are unchanged; results are diagnostics, not review evidence.
func (e Engine) Exec(ctx context.Context, id string, argv []string) (ExecResult, error) {
	if err := ValidateExecCommand(argv); err != nil {
		return ExecResult{}, err
	}
	c, err := e.Snapshot(ctx, id)
	if err != nil {
		return ExecResult{}, err
	}
	image, host, err := e.verifierImage(ctx)
	if err != nil {
		return ExecResult{}, err
	}
	run := e
	run.Verification.Command = append([]string(nil), argv...)
	run.Verification.Timeout = 2 * time.Minute
	r, err := run.runSnapshot(ctx, host, image, c.CandidateCommit)
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Commit: c.CandidateCommit, ExitCode: r.ExitCode, Output: r.Output}, nil
}
