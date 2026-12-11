package maintenance

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"
)

const (
	// DefaultExecTimeoutSeconds is used when a request does not choose a timeout.
	DefaultExecTimeoutSeconds = 120
	MinExecTimeoutSeconds     = 10
	MaxExecTimeoutSeconds     = 600
	// MaxExecDirBytes bounds the working directory path of an exploratory command.
	MaxExecDirBytes = 256
)

// ExecResult is the bounded outcome of an exploratory command.
type ExecResult struct {
	Commit         string `json:"commit"`
	ExitCode       int    `json:"exitCode"`
	Output         string `json:"output"`
	Dir            string `json:"dir,omitempty"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty"`
}

// ExecRequest describes an exploratory command. Dir is a slash-separated path
// relative to the repository root (empty means the root) and TimeoutSeconds
// bounds the run (zero means the default).
type ExecRequest struct {
	Command        []string
	Dir            string
	TimeoutSeconds int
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

// validateExecDir returns the normalized relative directory. It rejects every
// form that could leave the snapshot root before the path reaches the container.
func validateExecDir(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	if len(dir) > MaxExecDirBytes {
		return "", errors.New("dir must be at most 256 bytes")
	}
	if strings.ContainsRune(dir, 0) || strings.ContainsAny(dir, "\\:") {
		return "", errors.New("dir must be a slash-separated relative path without NUL, backslash or drive letter")
	}
	if strings.HasPrefix(dir, "/") {
		return "", errors.New("dir must be relative to the repository root")
	}
	for _, segment := range strings.Split(dir, "/") {
		if segment == ".." {
			return "", errors.New("dir must not contain .. segments")
		}
	}
	clean := path.Clean(dir)
	if clean == "." {
		return "", nil
	}
	return clean, nil
}

// ValidateExecRequest bounds a request and returns it with the working
// directory normalized and the default timeout applied.
func ValidateExecRequest(r ExecRequest) (ExecRequest, error) {
	if err := ValidateExecCommand(r.Command); err != nil {
		return ExecRequest{}, err
	}
	dir, err := validateExecDir(r.Dir)
	if err != nil {
		return ExecRequest{}, err
	}
	r.Dir = dir
	if r.TimeoutSeconds == 0 {
		r.TimeoutSeconds = DefaultExecTimeoutSeconds
	}
	if r.TimeoutSeconds < MinExecTimeoutSeconds || r.TimeoutSeconds > MaxExecTimeoutSeconds {
		return ExecRequest{}, errors.New("timeoutSeconds must be between 10 and 600")
	}
	r.Command = append([]string(nil), r.Command...)
	return r, nil
}

// Exec runs argv in the repository root with the default timeout.
func (e Engine) Exec(ctx context.Context, id string, argv []string) (ExecResult, error) {
	return e.RunExec(ctx, id, ExecRequest{Command: argv})
}

// RunExec freezes the workspace and runs the request against that snapshot in
// the same offline, read-only, unprivileged verifier container. The workspace
// and host are unchanged; results are diagnostics, not review evidence.
func (e Engine) RunExec(ctx context.Context, id string, req ExecRequest) (ExecResult, error) {
	req, err := ValidateExecRequest(req)
	if err != nil {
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
	run.Verification.Command = req.Command
	run.Verification.Timeout = time.Duration(req.TimeoutSeconds) * time.Second
	r, err := run.runSnapshotIn(ctx, host, image, c.CandidateCommit, req.Dir)
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Commit: c.CandidateCommit, ExitCode: r.ExitCode, Output: r.Output, Dir: req.Dir, TimeoutSeconds: req.TimeoutSeconds}, nil
}
