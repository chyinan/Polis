package maintenance_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"polis/internal/maintenance"
	"polis/internal/runner"
)

func TestEngineWithTreeRunsPolicyCommandInPinnedCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	engine := maintenance.Engine{Repository: t.TempDir(), StateRoot: t.TempDir()}
	if err := os.WriteFile(filepath.Join(engine.Repository, "document.txt"), []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "document.txt"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "baseline"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = engine.Repository
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git setup: %v: %s", err, out)
		}
	}
	ctx := context.Background()
	if _, err := engine.Prepare(ctx, "exec-case", "HEAD"); err != nil {
		t.Fatal(err)
	}
	command, err := runner.DefaultCommandPolicy().Command([]string{"git", "ls-files"})
	if err != nil {
		t.Fatal(err)
	}
	var result runner.ExecResult
	var ranIn string
	err = engine.WithTree(ctx, "exec-case", func(tree string) error {
		ranIn = tree
		var runErr error
		result, runErr = runner.RunInDir(ctx, tree, command, 30*time.Second, 64<<10)
		return runErr
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || strings.TrimSpace(result.Output) != "document.txt" {
		t.Fatalf("git ls-files = %+v", result)
	}
	if filepath.Base(ranIn) != "tree" || !strings.HasPrefix(ranIn, filepath.Clean(engine.StateRoot)) && !strings.Contains(ranIn, "workspaces") {
		t.Fatalf("command did not run in the workspace checkout: %s", ranIn)
	}

	// The caller cannot choose the directory: unknown and malformed workspace
	// IDs never reach the callback.
	for _, id := range []string{"missing-case", "../exec-case", ""} {
		called := false
		if err := engine.WithTree(ctx, id, func(string) error { called = true; return nil }); err == nil || called {
			t.Fatalf("workspace %q: err=%v called=%v", id, err, called)
		}
	}
}
