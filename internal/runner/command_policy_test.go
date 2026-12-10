package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func policyCode(t *testing.T, err error) string {
	t.Helper()
	var policy *PolicyError
	if !errors.As(err, &policy) {
		t.Fatalf("expected a structured PolicyError, got %v", err)
	}
	return policy.Code
}

func TestCommandPolicyAllowsReadOnlyGit(t *testing.T) {
	policy := DefaultCommandPolicy()
	for _, argv := range [][]string{
		{"git", "status"},
		{"git", "status", "--short"},
		{"git", "log", "--oneline", "-n", "5"},
		{"git", "log", "--format=%H", "HEAD~2..HEAD"},
		{"git", "diff", "HEAD~1", "--", "internal/runner"},
		{"git", "show", "HEAD:README.md"},
		{"git", "ls-files"},
		{"go", "vet", "./..."},
		{"go", "list", "-json", "./internal/..."},
	} {
		if err := policy.Validate(argv); err != nil {
			t.Errorf("%v refused: %v", argv, err)
		}
	}
	command, err := policy.Command([]string{"git", "status"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(command, " ")
	if command[0] != "git" || !strings.Contains(joined, "core.fsmonitor=false") || !strings.Contains(joined, "core.hooksPath=") || command[len(command)-1] != "status" {
		t.Fatalf("git must run with fsmonitor and hooks disabled, got %v", command)
	}
	goCommand, err := policy.Command([]string{"go", "vet", "./..."})
	if err != nil || strings.Join(goCommand, " ") != "go vet ./..." {
		t.Fatalf("go commands pass through unchanged, got %v, %v", goCommand, err)
	}
}

func TestCommandPolicyRejectsShellMetacharacters(t *testing.T) {
	policy := DefaultCommandPolicy()
	for _, meta := range []string{";", "|", "&", ">", "<", "`", "$", "\n", "\r", "\x00"} {
		argv := []string{"git", "log", "HEAD" + meta + "id"}
		if got := policyCode(t, policy.Validate(argv)); got != PolicyShellMetacharacter {
			t.Errorf("%q: code = %s", meta, got)
		}
		if command, err := policy.Command(argv); err == nil || command != nil {
			t.Errorf("%q produced a runnable command %v", meta, command)
		}
	}
}

func TestCommandPolicyRejectsPathEscapeAndRedirectFlags(t *testing.T) {
	policy := DefaultCommandPolicy()
	for _, c := range []struct {
		argv []string
		code string
	}{
		{[]string{"git", "show", "../outside"}, PolicyPathEscape},
		{[]string{"git", "diff", "--", "/etc/passwd"}, PolicyPathEscape},
		{[]string{"git", "diff", "--", `C:\Windows\win.ini`}, PolicyPathEscape},
		{[]string{"git", "show", "HEAD:../secret"}, PolicyPathEscape},
		{[]string{"git", "ls-files", "~/.ssh"}, PolicyPathEscape},
		{[]string{"git", "log", "--pathspec-from-file=/etc/passwd"}, PolicyPathEscape},
		{[]string{"go", "list", "./a/../../b"}, PolicyPathEscape},
		{[]string{"git", "-C", "x", "status"}, PolicyForbiddenFlag},
		{[]string{"git", "status", "--git-dir=.git"}, PolicyForbiddenFlag},
		{[]string{"git", "status", "--work-tree=x"}, PolicyForbiddenFlag},
		{[]string{"git", "diff", "--output=patch.txt"}, PolicyForbiddenFlag},
		{[]string{"git", "diff", "--ext-diff"}, PolicyForbiddenFlag},
		{[]string{"git", "diff", "--no-index", "a", "b"}, PolicyForbiddenFlag},
		{[]string{"git", "log", "-ofile"}, PolicyForbiddenFlag},
		{[]string{"go", "vet", "-vettool=tool", "./..."}, PolicyForbiddenFlag},
		{[]string{"go", "list", "-toolexec=tool", "./..."}, PolicyForbiddenFlag},
		{[]string{"go", "list", "-exec", "tool", "./..."}, PolicyForbiddenFlag},
		{[]string{"go", "vet", "--overlay=o.json", "./..."}, PolicyForbiddenFlag},
	} {
		if got := policyCode(t, policy.Validate(c.argv)); got != c.code {
			t.Errorf("%q: code = %s, want %s", c.argv, got, c.code)
		}
	}
}

func TestCommandPolicyRejectsUnknownProgram(t *testing.T) {
	policy := DefaultCommandPolicy()
	for _, c := range []struct {
		argv []string
		code string
	}{
		{nil, PolicyEmptyCommand},
		{[]string{""}, PolicyEmptyCommand},
		{[]string{"rm", "-rf", "x"}, PolicyProgramNotAllowed},
		{[]string{"sh", "-c", "ls"}, PolicyProgramNotAllowed},
		{[]string{"/usr/bin/git", "status"}, PolicyProgramNotAllowed},
		{[]string{"GIT", "status"}, PolicyProgramNotAllowed},
		{[]string{"git"}, PolicySubcommandNotAllowed},
		{[]string{"git", "push"}, PolicySubcommandNotAllowed},
		{[]string{"git", "checkout", "HEAD"}, PolicySubcommandNotAllowed},
		{[]string{"go", "test", "./..."}, PolicySubcommandNotAllowed},
		{[]string{"go", "build", "./..."}, PolicySubcommandNotAllowed},
		{[]string{"go", "run", "main.go"}, PolicySubcommandNotAllowed},
	} {
		if got := policyCode(t, policy.Validate(c.argv)); got != c.code {
			t.Errorf("%q: code = %s, want %s", c.argv, got, c.code)
		}
	}
	if err := (CommandPolicy{}).Validate([]string{"git", "status"}); policyCode(t, err) != PolicyProgramNotAllowed {
		t.Fatal("an empty policy must allow nothing")
	}
}

func TestExecEnvironmentDropsAmbientSecrets(t *testing.T) {
	parent := []string{"PATH=/usr/bin", "POLIS_DATABASE_URL=postgres://secret", "OPENAI_API_KEY=k", "GOFLAGS=-mod=mod", "GOPROXY=https://proxy.example", "GOMODCACHE=/cache/mod"}
	env := ExecEnvironment(parent, "/tmp/home")
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, forbidden := range []string{"POLIS_DATABASE_URL", "OPENAI_API_KEY", "proxy.example", "-mod=mod"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("environment leaked %q", forbidden)
		}
	}
	for _, required := range []string{"\nPATH=/usr/bin\n", "\nHOME=/tmp/home\n", "\nGOPROXY=off\n", "\nGOFLAGS=-mod=readonly\n", "\nGOTOOLCHAIN=local\n", "\nGOMODCACHE=/cache/mod\n"} {
		if !strings.Contains(joined, required) {
			t.Errorf("environment missing %q", strings.TrimSpace(required))
		}
	}
}

// TestRunInDirHelperProcess is the child side of the RunInDir tests. The runner
// clears the environment, so the mode travels in argv after a bare "--".
func TestRunInDirHelperProcess(t *testing.T) {
	mode := ""
	for i, arg := range os.Args {
		if arg == "--polis-helper" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
		}
	}
	switch mode {
	case "":
		return
	case "flood":
		_, _ = os.Stdout.WriteString(strings.Repeat("x", 1<<20))
		os.Exit(0)
	case "exit3":
		fmt.Fprint(os.Stderr, "boom")
		fmt.Fprint(os.Stdout, "out")
		os.Exit(3)
	case "cwd":
		wd, _ := os.Getwd()
		fmt.Fprint(os.Stdout, wd)
		os.Exit(0)
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(97)
}

func helperArgv(t *testing.T, mode string) []string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{executable, "-test.run=^TestRunInDirHelperProcess$", "--", "--polis-helper", mode}
}

func TestRunInDirTruncatesOutputAndReportsExitCode(t *testing.T) {
	dir := t.TempDir()

	flood, err := RunInDir(context.Background(), dir, helperArgv(t, "flood"), 20*time.Second, 1024)
	if err != nil {
		t.Fatalf("flood: %v", err)
	}
	if !flood.Truncated || len(flood.Output) != 1024 || flood.TimedOut {
		t.Fatalf("flood: truncated=%v len=%d timedOut=%v", flood.Truncated, len(flood.Output), flood.TimedOut)
	}
	if flood.ExitCode == 0 {
		t.Fatal("a process stopped at the output cap must not report success")
	}

	failed, err := RunInDir(context.Background(), dir, helperArgv(t, "exit3"), 20*time.Second, 4096)
	if err != nil {
		t.Fatalf("exit3: %v", err)
	}
	if failed.ExitCode != 3 || failed.Truncated || failed.TimedOut || !strings.Contains(failed.Output, "boom") || !strings.Contains(failed.Output, "out") {
		t.Fatalf("exit3: %+v", failed)
	}

	cwd, err := RunInDir(context.Background(), dir, helperArgv(t, "cwd"), 20*time.Second, 4096)
	if err != nil || cwd.ExitCode != 0 || strings.TrimSpace(cwd.Output) == "" {
		t.Fatalf("cwd: %+v, %v", cwd, err)
	}
}

func TestRunInDirTimesOut(t *testing.T) {
	started := time.Now()
	result, err := RunInDir(context.Background(), t.TempDir(), helperArgv(t, "sleep"), 400*time.Millisecond, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if !result.TimedOut || result.ExitCode == 0 {
		t.Fatalf("expected a timed-out result, got %+v", result)
	}
	if elapsed := time.Since(started); elapsed > 15*time.Second {
		t.Fatalf("the process was not killed promptly: %s", elapsed)
	}
}

func TestRunInDirReportsLaunchFailureWithoutProcess(t *testing.T) {
	_, err := RunInDir(context.Background(), t.TempDir(), []string{"polis-definitely-missing-binary"}, time.Second, 1024)
	var failure *LaunchFailure
	if !errors.As(err, &failure) || failure.ProcessCreated {
		t.Fatalf("expected a launch failure with no process, got %v", err)
	}
	if _, err := RunInDir(context.Background(), "", []string{"x"}, time.Second, 1024); err == nil {
		t.Fatal("an empty directory must be refused")
	}
}
