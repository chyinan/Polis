package maintenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type VerificationProfile struct {
	Image   string
	Command []string
	Timeout time.Duration
}

type VerificationRun struct {
	ExitCode    int    `json:"exitCode"`
	Output      string `json:"output"`
	Outcome     string `json:"outcome"`
	TestsPassed int    `json:"testsPassed,omitempty"`
	TestsFailed int    `json:"testsFailed,omitempty"`
	executed    map[string]struct{}
	failedNames map[string]struct{}
}

type VerificationResult struct {
	BaseCommit           string          `json:"baseCommit"`
	CandidateCommit      string          `json:"candidateCommit"`
	BaselineTree         string          `json:"baselineTree"`
	RegressionTests      []string        `json:"regressionTests"`
	Command              []string        `json:"command"`
	Image                string          `json:"image"`
	Baseline             VerificationRun `json:"baseline"`
	Candidate            VerificationRun `json:"candidate"`
	MissingBaselineTests []string        `json:"missingBaselineTests,omitempty"`
	RepairedTests        []string        `json:"repairedTests,omitempty"`
	// BaselineSuite is the unmodified base commit. It runs only when the added
	// tests cannot build against the baseline, i.e. they exercise new APIs, so
	// a new capability can prove the baseline suite still passes in full.
	BaselineSuite *VerificationRun `json:"baselineSuite,omitempty"`
	// NewTests are top-level tests the candidate passes that the baseline
	// suite never executed: evidence for a new capability.
	NewTests []string `json:"newTests,omitempty"`
	Passed   bool     `json:"passed"`
	Diff     string   `json:"-"`
}

// RepairEvidence reports a named baseline test failure the candidate repairs.
func (r VerificationResult) RepairEvidence() bool {
	return r.Baseline.Outcome == "test_failed" && len(r.RepairedTests) > 0 && strings.TrimSpace(r.RepairedTests[0]) != ""
}

// FeatureEvidence reports added tests that need the candidate to build, pass
// on it, and leave the complete, unmodified baseline suite passing.
func (r VerificationResult) FeatureEvidence() bool {
	s := r.BaselineSuite
	return r.Baseline.Outcome == "build_failed" && len(r.RegressionTests) > 0 && s != nil &&
		s.Outcome == "passed" && s.ExitCode == 0 && s.TestsPassed > 0 && s.TestsFailed == 0 &&
		len(r.NewTests) > 0 && strings.TrimSpace(r.NewTests[0]) != ""
}

// AutonomousEvidence is the evidence an unrequested change needs: a repaired
// failing test, or new named tests over an intact baseline suite.
func (r VerificationResult) AutonomousEvidence() bool {
	return r.RepairEvidence() || r.FeatureEvidence()
}

var imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Resolve once before transmitting source. The Docker CLI otherwise follows
// mutable contexts, which can point to an SSH or TCP daemon outside this host.
func localDockerHost(ctx context.Context) (string, error) {
	host := os.Getenv("DOCKER_HOST")
	if host == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		cmd := exec.CommandContext(ctx, "docker", "context", "inspect", "--format", `{{(index .Endpoints "docker").Host}}`)
		raw, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("resolve local Docker context: %w", err)
		}
		host = strings.TrimSpace(string(raw))
	}
	if strings.HasPrefix(host, "npipe:////./pipe/") && !strings.ContainsAny(strings.TrimPrefix(host, "npipe:////./pipe/"), "/\\") && len(host) > len("npipe:////./pipe/") {
		return host, nil
	}
	if strings.HasPrefix(host, "unix:///") && !strings.HasPrefix(host, "unix:////") && len(host) > len("unix:///") {
		return host, nil
	}
	return "", errors.New("repository verification requires a local Docker socket or Windows named pipe")
}

func dockerAt(ctx context.Context, host string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host", host}, args...)...)
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		if !strings.EqualFold(name, "DOCKER_HOST") && !strings.EqualFold(name, "DOCKER_CONTEXT") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd
}

func (e Engine) verifierImage(ctx context.Context) (image, host string, err error) {
	profile := e.Verification
	if profile.Image == "" || strings.HasPrefix(profile.Image, "-") || len(profile.Command) == 0 || profile.Command[0] == "" {
		return "", "", errors.New("configure a local Linux verifier image and a trusted project test command")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	host, err = localDockerHost(ctx)
	if err != nil {
		return "", "", err
	}
	cmd := dockerAt(ctx, host, "image", "inspect", "--format", `{{.Id}} {{.Os}} {{if index .Config "Volumes"}}volumes{{else}}none{{end}}`, "--", profile.Image)
	var out = cappedOutput{limit: 2048}
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("Docker verifier image %s is unavailable: %w: %s", profile.Image, err, out.String())
	}
	fields := strings.Fields(out.String())
	if len(fields) != 3 || !imageID.MatchString(fields[0]) || fields[1] != "linux" || fields[2] != "none" {
		return "", "", errors.New("expected a local, immutable Linux verifier image without declared volumes")
	}
	return fields[0], host, nil
}

func (e Engine) CheckVerifier(ctx context.Context) error {
	_, _, err := e.verifierImage(ctx)
	return err
}

// comparisonTree adds candidate-authored regression tests to the baseline.
// Only an isolated temporary index is modified; the checkout and original
// base commit remain available to review and reproduce the comparison.
func (e Engine) comparisonTree(ctx context.Context, c Candidate) (string, []string, error) {
	baseTree, err := e.git(ctx, e.Repository, 256, "rev-parse", c.BaseCommit+"^{tree}")
	if err != nil {
		return "", nil, err
	}
	changes, err := e.git(ctx, e.Repository, diffLimit, "diff", "--name-status", "--no-renames", "-z", c.BaseCommit, c.CandidateCommit, "--")
	if err != nil {
		return "", nil, err
	}
	items := strings.Split(strings.TrimSuffix(changes, "\x00"), "\x00")
	if len(items)%2 != 0 {
		return "", nil, errors.New("invalid Git changed-path listing")
	}
	tests := []string{}
	testPathsSize := 0
	for i := 0; i < len(items); i += 2 {
		name := items[i+1]
		if !baselineTest(name) {
			continue
		}
		if items[i] != "A" {
			return "", nil, errors.New("candidate changes a protected baseline test: " + name)
		}
		tests = append(tests, name)
		testPathsSize += len(name)
		if len(tests) > 128 || testPathsSize > 8<<10 {
			return "", nil, errors.New("narrow the change to fit the regression-test evidence budget")
		}
	}
	if len(tests) == 0 {
		return strings.TrimSpace(baseTree), tests, nil
	}
	dir, err := os.MkdirTemp(e.StateRoot, "comparison-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	run := func(args ...string) (string, error) {
		cmd := e.gitCmd(ctx, e.Repository, args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
		return runGitOutput(cmd, 4096, args[0])
	}
	if _, err = run("read-tree", c.BaseCommit); err != nil {
		return "", nil, err
	}
	for _, name := range tests {
		obj, err := e.git(ctx, e.Repository, 4096, "ls-tree", "--format=%(objectmode) %(objectname)", c.CandidateCommit, "--", name)
		if err != nil {
			return "", nil, err
		}
		fields := strings.Fields(obj)
		if len(fields) != 2 || (fields[0] != "100644" && fields[0] != "100755") || !commitID.MatchString(fields[1]) {
			return "", nil, errors.New("expected a regular regression test file")
		}
		if _, err = run("update-index", "--add", "--cacheinfo", fields[0], fields[1], name); err != nil {
			return "", nil, err
		}
	}
	tree, err := run("write-tree")
	return strings.TrimSpace(tree), tests, err
}

func baselineTest(name string) bool { return strings.HasSuffix(strings.ToLower(name), "_test.go") }

func (e Engine) Verify(ctx context.Context, id string) (VerificationResult, error) {
	var result VerificationResult
	c, err := e.Snapshot(ctx, id)
	if err != nil {
		return result, err
	}
	result.BaseCommit, result.CandidateCommit = c.BaseCommit, c.CandidateCommit
	if c.BaseCommit == c.CandidateCommit {
		return result, errors.New("verification requires a changed candidate")
	}
	result.Diff, err = e.candidateDiff(ctx, c)
	if err != nil {
		return result, err
	}
	if len(result.Diff) > 512<<10 {
		return result, errors.New("the patch exceeds 512 KiB; narrow the change before validation")
	}
	result.BaselineTree, result.RegressionTests, err = e.comparisonTree(ctx, c)
	if err != nil {
		return result, err
	}
	var host string
	result.Image, host, err = e.verifierImage(ctx)
	if err != nil {
		return result, err
	}
	result.Command = slices.Clone(e.Verification.Command)
	result.Baseline, err = e.runSnapshot(ctx, host, result.Image, result.BaselineTree)
	if err != nil {
		return result, fmt.Errorf("baseline verification: %w", err)
	}
	if result.Baseline.Outcome == "build_failed" && len(result.RegressionTests) > 0 {
		// The added tests reference new code. Run the pure baseline so the
		// candidate must still execute and pass every existing test.
		suite, err := e.runSnapshot(ctx, host, result.Image, c.BaseCommit)
		if err != nil {
			return result, fmt.Errorf("baseline suite verification: %w", err)
		}
		result.BaselineSuite = &suite
	}
	result.Candidate, err = e.runSnapshot(ctx, host, result.Image, c.CandidateCommit)
	if err != nil {
		return result, fmt.Errorf("candidate verification: %w", err)
	}
	result.compareTests()
	return result, nil
}

func (r *VerificationResult) compareTests() {
	missing := make(map[string]struct{})
	for name := range r.Baseline.executed {
		if _, ok := r.Candidate.executed[name]; !ok {
			missing[name] = struct{}{}
		}
	}
	if r.BaselineSuite != nil {
		for name := range r.BaselineSuite.executed {
			if _, ok := r.Candidate.executed[name]; !ok {
				missing[name] = struct{}{}
			}
		}
	}
	for name := range missing {
		r.MissingBaselineTests = append(r.MissingBaselineTests, name)
	}
	slices.Sort(r.MissingBaselineTests)
	if len(r.MissingBaselineTests) > 0 && r.Candidate.Outcome == "passed" {
		r.Candidate.Outcome = "baseline_tests_missing"
	}
	r.Passed = r.Candidate.Outcome == "passed" && r.Baseline.Outcome != "incomplete_test_inventory" &&
		(r.BaselineSuite == nil || r.BaselineSuite.Outcome != "incomplete_test_inventory")
	if r.Passed && r.BaselineSuite != nil && r.BaselineSuite.Outcome == "passed" {
		for name := range r.Candidate.executed {
			if _, old := r.BaselineSuite.executed[name]; !old {
				if _, failed := r.Candidate.failedNames[name]; !failed {
					r.NewTests = append(r.NewTests, name)
				}
			}
		}
		slices.Sort(r.NewTests)
		if len(r.NewTests) > 16 {
			r.NewTests = r.NewTests[:16]
		}
	}
	if len(r.MissingBaselineTests) > 32 {
		r.MissingBaselineTests = r.MissingBaselineTests[:32]
	}
	if r.Passed && r.Baseline.Outcome == "test_failed" {
		for name := range r.Baseline.failedNames {
			if _, present := r.Candidate.executed[name]; present {
				r.RepairedTests = append(r.RepairedTests, name)
			}
		}
		slices.Sort(r.RepairedTests)
		if len(r.RepairedTests) > 16 {
			r.RepairedTests = r.RepairedTests[:16]
		}
	}
}

type limitedArchive struct {
	w         io.Writer
	remaining int64
}

func (a *limitedArchive) Write(p []byte) (int, error) {
	if int64(len(p)) > a.remaining {
		return 0, errors.New("source archive exceeds 512 MiB")
	}
	n, err := a.w.Write(p)
	a.remaining -= int64(n)
	return n, err
}

// Go emits one JSON event per line. Keep authoritative build/test counts
// separately from the bounded human-readable log so a long run retains its verdict.
type verificationLog struct {
	text           cappedOutput
	tail           [8 << 10]byte
	tailAt         int
	goJSON         bool
	line           []byte
	dropLine       bool
	passed, failed int
	buildFailed    bool
	executed       map[string]struct{}
	failedNames    map[string]struct{}
	incomplete     bool
}

func (l *verificationLog) appendText(p []byte) {
	_, _ = l.text.Write(p)
	if len(p) >= len(l.tail) {
		copy(l.tail[:], p[len(p)-len(l.tail):])
		l.tailAt = 0
		return
	}
	n := copy(l.tail[l.tailAt:], p)
	copy(l.tail[:], p[n:])
	l.tailAt = (l.tailAt + len(p)) % len(l.tail)
}

func (l *verificationLog) excerpt() string {
	if !l.text.truncated {
		return l.text.String()
	}
	head := l.text.buffer.Bytes()
	if len(head) > len(l.tail) {
		head = head[:len(head)-len(l.tail)]
	}
	return string(head) + "\n[verifier output truncated]\n" + string(l.tail[l.tailAt:]) + string(l.tail[:l.tailAt])
}

func (l *verificationLog) Write(p []byte) (int, error) {
	n := len(p)
	if !l.goJSON {
		l.appendText(p)
		return n, nil
	}
	for len(p) > 0 {
		next := bytes.IndexByte(p, '\n')
		chunk := p
		if next >= 0 {
			chunk = p[:next]
		}
		if !l.dropLine {
			if len(l.line)+len(chunk) > 256<<10 {
				l.dropLine = true
				l.incomplete = true
				l.line = nil
			} else {
				l.line = append(l.line, chunk...)
			}
		}
		if next < 0 {
			break
		}
		if !l.dropLine {
			l.consumeLine(l.line)
		}
		l.line = l.line[:0]
		l.dropLine = false
		p = p[next+1:]
	}
	return n, nil
}

func (l *verificationLog) consumeLine(line []byte) {
	var event struct{ Action, Test, Package, Output, FailedBuild string }
	if json.Unmarshal(line, &event) != nil || event.Action == "" {
		l.appendText(line)
		l.appendText([]byte("\n"))
		return
	}
	switch event.Action {
	case "pass":
		if event.Test != "" {
			l.passed++
		}
	case "fail":
		if event.Test != "" {
			l.failed++
		}
	case "build-fail":
		l.buildFailed = true
	}
	if event.FailedBuild != "" {
		l.buildFailed = true
	}
	if (event.Action == "pass" || event.Action == "fail") && event.Package != "" && event.Test != "" && !strings.Contains(event.Test, "/") {
		if l.executed == nil {
			l.executed = make(map[string]struct{})
		}
		name := event.Package + "." + event.Test
		if _, exists := l.executed[name]; !exists {
			if len(l.executed) >= 16384 || len(name) > 1025 {
				l.incomplete = true
			} else {
				l.executed[name] = struct{}{}
			}
		}
		if event.Action == "fail" && !l.incomplete {
			if l.failedNames == nil {
				l.failedNames = make(map[string]struct{})
			}
			l.failedNames[name] = struct{}{}
		}
	}
	if event.Output != "" {
		l.appendText([]byte(event.Output))
	}
}

func (l *verificationLog) result(exit int) VerificationRun {
	if len(l.line) > 0 {
		l.consumeLine(l.line)
	}
	out := VerificationRun{ExitCode: exit, Output: strings.ToValidUTF8(l.excerpt(), "�"), TestsPassed: l.passed, TestsFailed: l.failed, executed: l.executed, failedNames: l.failedNames}
	switch {
	case l.incomplete:
		out.Outcome = "incomplete_test_inventory"
	case l.buildFailed:
		out.Outcome = "build_failed"
	case l.failed > 0:
		out.Outcome = "test_failed"
	case exit != 0:
		out.Outcome = "command_failed"
	case l.goJSON && l.passed == 0:
		out.Outcome = "no_tests_passed"
	default:
		out.Outcome = "passed"
	}
	if len(l.failedNames) > 0 {
		out.Output = l.withFailureSummary(out.Output)
	}
	return out
}

func (l *verificationLog) withFailureSummary(output string) string {
	names := make([]string, 0, len(l.failedNames))
	for name := range l.failedNames {
		names = append(names, name)
	}
	slices.Sort(names)

	// Fit inside the persisted 3 KiB head excerpt.
	const omitted = "[more failed tests omitted]\n"
	const marker = "\n[verifier output truncated]\n"
	limit := min(2<<10, l.text.limit)
	var summary strings.Builder
	summary.WriteString("Failed tests:\n")
	for _, name := range names {
		if summary.Len()+len(name)+1+len(omitted) > limit {
			summary.WriteString(omitted)
			break
		}
		summary.WriteString(name)
		summary.WriteByte('\n')
	}
	if summary.Len()+len(marker) > l.text.limit {
		return output
	}
	if summary.Len()+len(output) > l.text.limit {
		budget := l.text.limit - summary.Len() - len(marker)
		tail := min(len(l.tail), budget/2)
		// Use the original head buffer to avoid repeating its truncation marker.
		head := l.text.buffer.Bytes()[:min(l.text.buffer.Len(), budget-tail)]
		output = strings.ToValidUTF8(string(head), "") + marker + strings.ToValidUTF8(output[len(output)-tail:], "")
	}
	return summary.String() + output
}

func (e Engine) runSnapshot(ctx context.Context, host, image, revision string) (result VerificationRun, runError error) {
	result = VerificationRun{ExitCode: -1}
	timeout := e.Verification.Timeout
	if timeout <= 0 || timeout > 15*time.Minute {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	archive, err := os.CreateTemp(e.StateRoot, "source-*.tar")
	if err != nil {
		return result, err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	git := e.gitCmd(ctx, e.Repository, "archive", "--format=tar", revision)
	git.Stdout = &limitedArchive{archive, 512 << 20}
	diag := cappedOutput{limit: 2048}
	git.Stderr = &diag
	if err = git.Run(); err != nil {
		return result, fmt.Errorf("archive frozen source: %w: %s", err, diag.String())
	}
	if _, err = archive.Seek(0, io.SeekStart); err != nil {
		return result, err
	}
	name := "polis-verify-" + uniqueSuffix()
	// No host directories, sockets or credentials enter the container. The
	// source and build cache exist only in resource-bounded tmpfs mounts.
	args := []string{"run", "--interactive", "--name", name, "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65534:65534",
		"--pids-limit=256", "--memory=2g", "--memory-swap=2g", "--cpus=2", "--log-driver=none",
		"--tmpfs", "/workspace:rw,nosuid,nodev,exec,size=768m,mode=1777", "--tmpfs", "/tmp:rw,nosuid,nodev,exec,size=1g,mode=1777", "--workdir=/workspace",
		"--env=HOME=/tmp", "--env=GOCACHE=/tmp/go-cache", "--env=GOTOOLCHAIN=local", "--env=GOPROXY=off", "--env=GOSUMDB=off", "--entrypoint=/bin/sh", image,
		"-c", `tar -xf - || exit 124; exec timeout -k 3s "$@" </dev/null`, "polis-verifier", fmt.Sprintf("%ds", max(1, int(timeout.Seconds())))}
	args = append(args, e.Verification.Command...)
	cmd := dockerAt(ctx, host, args...)
	cmd.WaitDelay = 2 * time.Second
	command := e.Verification.Command
	log := verificationLog{text: cappedOutput{limit: 64 << 10}, goJSON: len(command) >= 3 && command[0] == "go" && command[1] == "test" && slices.Contains(command[2:], "-json")}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = &log, &log, archive
	// Killing the CLI cannot by itself stop an already-started container.
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		if err := dockerAt(cleanup, host, "rm", "-f", "-v", name).Run(); err != nil && runError == nil {
			runError = fmt.Errorf("clean up isolated verifier %s: %w", name, err)
		}
	}()
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	var exit *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exit) {
		return result, runErr
	}
	stateCmd := dockerAt(ctx, host, "inspect", "--format", "{{json .State}}", name)
	stateRaw, err := stateCmd.Output()
	if err != nil {
		return result, fmt.Errorf("cannot confirm isolated verifier exit: %w: %s", err, log.excerpt())
	}
	var state struct {
		Status, Error string
		ExitCode      int
		OOMKilled     bool
	}
	if json.Unmarshal(stateRaw, &state) != nil || state.Status != "exited" || state.Error != "" || state.OOMKilled || state.ExitCode < 0 || state.ExitCode >= 124 || state.ExitCode != cmd.ProcessState.ExitCode() {
		return result, fmt.Errorf("isolated verifier infrastructure failure (exit %d): %s %s", state.ExitCode, state.Error, log.excerpt())
	}
	return log.result(state.ExitCode), nil
}
