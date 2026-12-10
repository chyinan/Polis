// pattern: Functional Core
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Policy codes are stable so callers and tests can match on them.
const (
	PolicyEmptyCommand         = "empty_command"
	PolicyProgramNotAllowed    = "program_not_allowed"
	PolicySubcommandNotAllowed = "subcommand_not_allowed"
	PolicyShellMetacharacter   = "shell_metacharacter"
	PolicyPathEscape           = "path_escape"
	PolicyForbiddenFlag        = "forbidden_flag"
)

// shellMetacharacters are refused even though commands never pass through a
// shell: a refused argument is a clearer signal than a silently literal one.
const shellMetacharacters = ";|&><`$\n\r\x00"

// PolicyError is the structured reason a command was refused before any
// process was created.
type PolicyError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *PolicyError) Error() string { return e.Code + ": " + e.Message }

// CommandPolicy is an allowlist of program -> permitted subcommand prefixes.
type CommandPolicy struct {
	Allowed map[string][][]string
}

// DefaultCommandPolicy permits read-only diagnostics. It deliberately cannot
// run tests (those only run through repository_verify) and excludes go build,
// which writes a binary into the working directory.
func DefaultCommandPolicy() CommandPolicy {
	return CommandPolicy{Allowed: map[string][][]string{
		"git": {{"status"}, {"log"}, {"diff"}, {"show"}, {"ls-files"}},
		"go":  {{"vet"}, {"list"}},
	}}
}

// Flags that execute another program, write a file, or leave the checkout.
var forbiddenLongFlags = map[string]bool{
	"git-dir": true, "work-tree": true, "namespace": true, "exec": true, "exec-path": true,
	"toolexec": true, "vettool": true, "overlay": true, "modfile": true, "pkgdir": true,
	"output": true, "ext-diff": true, "textconv": true, "upload-pack": true, "no-index": true,
}

func driveLetterPath(v string) bool {
	return len(v) >= 3 && (v[0] >= 'a' && v[0] <= 'z' || v[0] >= 'A' && v[0] <= 'Z') && v[1] == ':' && (v[2] == '/' || v[2] == '\\')
}

// escapesCheckout reports absolute paths, home references and parent
// components, both in a bare argument and in the value of --flag=value.
func escapesCheckout(arg string) bool {
	candidates := []string{arg}
	if _, value, ok := strings.Cut(arg, "="); ok {
		candidates = append(candidates, value)
	}
	for _, v := range candidates {
		if v == "" {
			continue
		}
		if strings.HasPrefix(v, "..") || strings.HasPrefix(v, "/") || strings.HasPrefix(v, `\`) || strings.HasPrefix(v, "~") || filepath.IsAbs(v) || driveLetterPath(v) {
			return true
		}
		parts := strings.FieldsFunc(v, func(r rune) bool { return r == '/' || r == '\\' || r == ':' })
		for _, part := range parts {
			if part == ".." {
				return true
			}
		}
	}
	return false
}

func forbiddenFlag(arg string) bool {
	if !strings.HasPrefix(arg, "-") || arg == "-" || arg == "--" {
		return false
	}
	name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	if forbiddenLongFlags[name] {
		return true
	}
	// Short flags that redirect the working directory (-C dir) or name an
	// output file (-o file), with or without an attached value.
	return !strings.HasPrefix(arg, "--") && (strings.HasPrefix(name, "C") || strings.HasPrefix(name, "o"))
}

// Validate decides whether argv may run. It performs no I/O.
func (p CommandPolicy) Validate(argv []string) error {
	if len(argv) == 0 || argv[0] == "" {
		return &PolicyError{PolicyEmptyCommand, "a command is required"}
	}
	subcommands, ok := p.Allowed[argv[0]]
	if !ok {
		return &PolicyError{PolicyProgramNotAllowed, fmt.Sprintf("program %q is not allowed", argv[0])}
	}
	for _, arg := range argv[1:] {
		if strings.ContainsAny(arg, shellMetacharacters) {
			return &PolicyError{PolicyShellMetacharacter, fmt.Sprintf("argument %q contains a shell metacharacter", arg)}
		}
		if escapesCheckout(arg) {
			return &PolicyError{PolicyPathEscape, fmt.Sprintf("argument %q leaves the assigned checkout", arg)}
		}
		if forbiddenFlag(arg) {
			return &PolicyError{PolicyForbiddenFlag, fmt.Sprintf("flag %q is not allowed", arg)}
		}
	}
	for _, prefix := range subcommands {
		if len(argv)-1 < len(prefix) {
			continue
		}
		match := true
		for i, word := range prefix {
			if argv[1+i] != word {
				match = false
				break
			}
		}
		if match {
			return nil
		}
	}
	return &PolicyError{PolicySubcommandNotAllowed, fmt.Sprintf("%s does not allow this subcommand", argv[0])}
}

// Command validates argv and returns the exact argv to execute. Git runs with
// the configured fsmonitor and hooks disabled so repository configuration
// cannot start another program.
func (p CommandPolicy) Command(argv []string) ([]string, error) {
	if err := p.Validate(argv); err != nil {
		return nil, err
	}
	if argv[0] == "git" {
		out := []string{"git", "--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull}
		return append(out, argv[1:]...), nil
	}
	return append([]string(nil), argv...), nil
}

// ExecResult is the outcome of RunInDir. A non-zero ExitCode is a result, not
// an error. ExitCode is -1 when the process was stopped by the runner.
type ExecResult struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
	TimedOut  bool   `json:"timedOut"`
}

// ExecEnvironment builds the complete child environment: an allowlist copied
// from parent plus fixed offline settings. Nothing else is inherited, so no
// credentials reach the command.
func ExecEnvironment(parent []string, home string) []string {
	env := []string{
		"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + home, "TEMP=" + home, "TMP=" + home,
		"LC_ALL=C", "GOFLAGS=-mod=readonly", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "CGO_ENABLED=0",
		"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_REPLACE_OBJECTS=1", "GIT_ALLOW_PROTOCOL=file",
	}
	hasCache := false
	for _, name := range []string{"PATH", "SystemRoot", "WINDIR", "SystemDrive", "PATHEXT", "COMSPEC", "GOROOT", "GOPATH", "GOMODCACHE", "GOCACHE"} {
		if value := environmentValue(parent, name); value != "" {
			env = append(env, name+"="+value)
			if name == "GOCACHE" {
				hasCache = true
			}
		}
	}
	if !hasCache {
		env = append(env, "GOCACHE="+filepath.Join(home, "gocache"))
	}
	return env
}

type execBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
	full      chan struct{}
	once      sync.Once
}

func (b *execBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	size := len(p)
	if room := b.limit - b.buf.Len(); size > room {
		b.truncated = true
		p = p[:room]
		b.once.Do(func() { close(b.full) })
	}
	b.buf.Write(p)
	return size, nil
}

func (b *execBuffer) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.ToValidUTF8(b.buf.String(), ""), b.truncated
}

// RunInDir runs argv in dir with the controlled environment. stdout and stderr
// are merged and capped at maxOutput bytes; reaching the cap or the time limit
// kills the whole process group. It does not apply a CommandPolicy: callers
// that accept untrusted argv must use CommandPolicy.Command first.
func RunInDir(ctx context.Context, dir string, argv []string, limit time.Duration, maxOutput int) (ExecResult, error) {
	var result ExecResult
	if dir == "" || limit <= 0 || maxOutput <= 0 {
		return result, &LaunchFailure{Phase: LaunchPhaseValidate, ReasonCode: LaunchReasonInvalidArgument, SafeMessage: "directory, time limit and output limit are required"}
	}
	home, err := os.MkdirTemp("", "polis-exec-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(home)
	spec, err := NewProcessLaunchSpec(argv, ExecEnvironment(os.Environ(), home), dir, ProcessLaunchDirectories{RuntimeHome: home, TempDirectory: home})
	if err != nil {
		return result, err
	}
	p, err := StartWithLaunchSpec("repository-exec", spec)
	if err != nil {
		return result, err
	}
	p.In.Close()
	defer p.Out.Close()
	defer p.Err.Close()
	buf := &execBuffer{limit: maxOutput, full: make(chan struct{})}
	var readers sync.WaitGroup
	for _, r := range []io.Reader{p.Out, p.Err} {
		readers.Add(1)
		go func(r io.Reader) {
			defer readers.Done()
			_, _ = io.Copy(buf, r)
		}(r)
	}
	exited := make(chan error, 1)
	go func() { exited <- p.WaitError() }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	var waitErr error
	stop := false
	select {
	case waitErr = <-exited:
	case <-buf.full:
		stop = true
	case <-timer.C:
		result.TimedOut = true
		stop = true
	case <-ctx.Done():
		stop = true
	}
	// Always signal the group: a child that exited may have left descendants
	// holding the output pipes open.
	if _, stopErr := p.Stop(); stopErr != nil {
		return result, stopErr
	}
	if stop {
		waitErr = <-exited
	}
	drained := make(chan struct{})
	go func() { readers.Wait(); close(drained) }()
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
		p.Out.Close()
		p.Err.Close()
		<-drained
	}
	result.Output, result.Truncated = buf.snapshot()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if waitErr != nil {
		var exit *exec.ExitError
		if !errors.As(waitErr, &exit) {
			return result, waitErr
		}
		result.ExitCode = exit.ExitCode()
	}
	return result, nil
}
