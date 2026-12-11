package kernel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"polis/internal/runner"
)

func TestProductCommandDirPrefersRepository(t *testing.T) {
	scratch := "scratch-dir"

	goRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(goRoot, "go.mod"), []byte("module example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if dir, kind := productCommandDir(goRoot, scratch); dir != goRoot || kind != "repository" {
		t.Fatalf("go.mod root: dir=%q kind=%q", dir, kind)
	}

	gitRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(gitRoot, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if dir, kind := productCommandDir(gitRoot, scratch); dir != gitRoot || kind != "repository" {
		t.Fatalf(".git root: dir=%q kind=%q", dir, kind)
	}

	empty := t.TempDir()
	for name, source := range map[string]string{
		"empty":   empty,
		"missing": filepath.Join(empty, "missing"),
		"unset":   "",
	} {
		if dir, kind := productCommandDir(source, scratch); dir != scratch || kind != "workspace" {
			t.Fatalf("%s: dir=%q kind=%q", name, dir, kind)
		}
	}

	file := filepath.Join(empty, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, kind := productCommandDir(file, scratch); kind != "workspace" {
		t.Fatalf("a plain file must not be a repository, kind=%q", kind)
	}
}

// The refusal path stays ahead of any process or CommandRoot use.
func TestProductCommandRefusedWithCommandRoot(t *testing.T) {
	employee := EmployeeTools{ProductSurface: true, CommandRoot: t.TempDir()}
	result, err := employee.call(context.Background(), "command_run", "run", []byte(`{"command":["rm","-rf","x"]}`))
	if err != nil || result.Error != "COMMAND_REFUSED" || result.Detail != runner.PolicyProgramNotAllowed || result.Data != nil {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func TestProductCommandRunsInCommandRoot(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go executable is not available")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/cmdroot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package cmdroot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Kernel is nil: the CommandRoot path must not read the handover.
	employee := EmployeeTools{ProductSurface: true, CommandRoot: root}
	result, err := employee.call(context.Background(), "command_run", "run", []byte(`{"command":["go","list","./..."]}`))
	if err != nil || result.Error != "" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	data, ok := result.Data.(productCommandResult)
	if !ok {
		t.Fatalf("data type = %T", result.Data)
	}
	if data.ExitCode != 0 || data.DirKind != "repository" || !strings.Contains(data.Output, "example.com/cmdroot") {
		t.Fatalf("data = %+v", data)
	}
}
