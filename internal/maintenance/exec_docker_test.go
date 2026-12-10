package maintenance

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Opt in with an operator-prepared Linux image; commands run only in Docker.
func TestIsolatedDockerExec(t *testing.T) {
	image := os.Getenv("POLIS_TEST_MAINTENANCE_IMAGE")
	if image == "" {
		t.Skip("set POLIS_TEST_MAINTENANCE_IMAGE to a prepared Linux Go image")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatal(err)
	}
	e := newBackendFixture(t)
	e.Verification = VerificationProfile{Image: image, Command: []string{"go", "test", "./..."}, Timeout: 3 * time.Minute}
	w := prepareFixture(t, e)
	ctx := context.Background()
	ok, err := e.Exec(ctx, w.ID, []string{"go", "build", "./..."})
	if err != nil || ok.ExitCode != 0 {
		t.Fatalf("build of unchanged workspace: %+v %v", ok, err)
	}
	broken := "package sample\nfunc Value() int { return undefinedName }\n"
	if err := e.Write(ctx, w.ID, "internal/sample/sample.go", broken); err != nil {
		t.Fatal(err)
	}
	bad, err := e.Exec(ctx, w.ID, []string{"go", "build", "./..."})
	if err != nil || bad.ExitCode == 0 || !strings.Contains(bad.Output, "undefinedName") {
		t.Fatalf("exec must see uncommitted changes: %+v %v", bad, err)
	}
	after, err := e.Read(ctx, w.ID, "internal/sample/sample.go")
	if err != nil || after != broken {
		t.Fatalf("exec changed the workspace: %q %v", after, err)
	}
}
