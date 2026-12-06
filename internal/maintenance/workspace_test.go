package maintenance

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func newMaintenanceFixture(t *testing.T) Engine {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "source")
	if err := os.Mkdir(repo, 0755); err != nil {
		t.Fatal(err)
	}
	e := Engine{Repository: repo, StateRoot: filepath.Join(root, "state")}
	execGit(t, e, repo, "init", "-q")
	for name, contents := range map[string]string{
		".gitignore":     "ignored/\n",
		"go.mod":         "module sample\n\ngo 1.25\n",
		"sample.go":      "package sample\nfunc Value() int { return 1 }\n",
		"sample_test.go": "package sample\nimport \"testing\"\nfunc TestNonNegative(t *testing.T) { if Value() < 0 { t.Fatal(Value()) } }\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	execGit(t, e, repo, "add", "--all")
	execGit(t, e, repo, "commit", "-qm", "baseline")
	return e
}

func execGit(t *testing.T, e Engine, dir string, args ...string) string {
	t.Helper()
	out, err := e.git(context.Background(), dir, 1<<20, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func prepareFixture(t *testing.T, e Engine) Workspace {
	t.Helper()
	w, err := e.Prepare(context.Background(), "case-one", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestDetachedWorkspaceTracksChangesWithoutTouchingCheckout(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	if err := e.Write(ctx, w.ID, "new/feature.go", "package new\n"); err != nil {
		t.Fatal(err)
	}
	if err := e.Write(ctx, w.ID, "sample.go", "package sample\nfunc Value() int { return 2 }\n"); err != nil {
		t.Fatal(err)
	}
	diff, err := e.Diff(ctx, w.ID)
	if err != nil || !strings.Contains(diff, "new/feature.go") || !strings.Contains(diff, "return 2") {
		t.Fatal(diff, err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.Snapshot(ctx, w.ID)
	if err != nil || c != again || c.BaseCommit == c.CandidateCommit || execGit(t, e, e.Repository, "rev-parse", c.CandidateCommit+"^") != w.BaseCommit {
		t.Fatal(c, again, err)
	}
	if s := execGit(t, e, e.Repository, "status", "--porcelain"); s != "" {
		t.Fatal("primary checkout changed", s)
	}
	if err = e.Remove(ctx, w.ID, "new/feature.go"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Read(ctx, w.ID, "new/feature.go"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = e.Write(ctx, w.ID, "nested/new.go", "content"); err != nil {
		t.Fatal(err)
	}
	items, err := e.List(ctx, w.ID, "nested")
	if err != nil || len(items) != 1 || items[0].Name != "new.go" {
		t.Fatal(items, err)
	}
	if got, err := e.Read(ctx, w.ID, "nested/new.go"); err != nil || got != "content" {
		t.Fatal(got, err)
	}
}

func TestWorkspaceRetriesKeepPinnedBase(t *testing.T) {
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	execGit(t, e, e.Repository, "commit", "--allow-empty", "-qm", "advance HEAD")
	newHead := execGit(t, e, e.Repository, "rev-parse", "HEAD")
	for _, base := range []string{"", "HEAD", w.BaseCommit} {
		again, err := e.Prepare(context.Background(), w.ID, base)
		if again != w || err != nil {
			t.Fatal(again, err)
		}
	}
	if _, err := e.Prepare(context.Background(), w.ID, newHead); err == nil {
		t.Fatal("accepted conflicting revision")
	}
}

func TestWindowsWorktreeChecksOutLongSourcePaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Git checkout regression")
	}
	e := newMaintenanceFixture(t)
	name := "internal/workbench/checkpoint_projection_integration_test.go"
	source := filepath.Join(e.Repository, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("package workbench\n"), 0644); err != nil {
		t.Fatal(err)
	}
	execGit(t, e, e.Repository, "add", "--", name)
	execGit(t, e, e.Repository, "commit", "-qm", "include nested source")
	for len(filepath.Join(e.StateRoot, "workspaces", "case-one", "tree", filepath.FromSlash(name))) <= 280 {
		e.StateRoot = filepath.Join(e.StateRoot, "operator-maintenance-state")
	}
	w := prepareFixture(t, e)
	content, err := e.Read(context.Background(), w.ID, name)
	if err != nil || content != "package workbench\n" {
		t.Fatal("read nested source from deep detached checkout", content, err)
	}
}

func TestSnippetEditsAndHostFilterPolicy(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	if err := e.Write(ctx, w.ID, "example.txt", "aaa"); err != nil {
		t.Fatal(err)
	}
	if err := e.Edit(ctx, w.ID, "example.txt", "aa", "b"); err == nil {
		t.Fatal("ambiguous overlapping edit accepted")
	}
	if err := e.Edit(ctx, w.ID, "example.txt", "aaa", "correct"); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Read(ctx, w.ID, "example.txt"); got != "correct" || err != nil {
		t.Fatal(got, err)
	}
	execGit(t, e, e.Repository, "config", "filter.dummy.clean", "unused-command")
	if _, err := e.Snapshot(ctx, w.ID); err == nil {
		t.Fatal("snapshot accepted host-side filter")
	}
	if _, err := e.Prepare(ctx, "new-case", ""); err == nil {
		t.Fatal("checkout accepted host-side filter")
	}
}

func TestWorktreeBindingAndInterruptedWrite(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	tree := filepath.Join(e.StateRoot, "workspaces", w.ID, "tree")
	if err := os.WriteFile(filepath.Join(tree, ".polis-write-interrupted"), []byte("incomplete"), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil || c.CandidateCommit != w.BaseCommit {
		t.Fatal("included unfinished write", c, err)
	}
	if err = os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+filepath.ToSlash(filepath.Join(e.Repository, ".git"))+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err = e.Write(ctx, w.ID, "sample.go", "wrong"); err == nil {
		t.Fatal("accepted worktree redirected to main index")
	}
	if _, err = e.Snapshot(ctx, w.ID); err == nil {
		t.Fatal("staged redirected source")
	}
}

func TestVerificationRejectsRemoteDockerEndpoint(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	for _, host := range []string{"tcp://somewhere.invalid:2375", "ssh://elsewhere", "npipe:////remote/pipe/docker", "unix:////remote/socket"} {
		t.Setenv("DOCKER_HOST", host)
		if _, err := localDockerHost(context.Background()); err == nil {
			t.Errorf("accepted remote Docker host %s", host)
		}
	}
}

func TestGoVerifierDistinguishesCompilationFromFailingTests(t *testing.T) {
	for _, tc := range []struct {
		event string
		exit  int
		want  string
	}{
		{`{"Action":"build-fail"}`, 1, "build_failed"},
		{`{"Action":"fail","Test":"TestBad"}`, 1, "test_failed"},
		{`{"Action":"skip","Test":"TestSkipped"}`, 0, "no_tests_passed"},
	} {
		log := verificationLog{goJSON: true, text: cappedOutput{limit: 64}}
		if _, err := log.Write([]byte(tc.event + "\n")); err != nil {
			t.Fatal(err)
		}
		if got := log.result(tc.exit); got.Outcome != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}

func TestCandidateMustStillExecuteBaselineTests(t *testing.T) {
	baseline, candidate := verificationLog{goJSON: true}, verificationLog{goJSON: true}
	baseline.consumeLine([]byte(`{"Package":"example","Test":"TestBaseline","Action":"pass"}`))
	candidate.consumeLine([]byte(`{"Package":"example","Test":"TestReplacement","Action":"pass"}`))
	result := VerificationResult{Baseline: baseline.result(0), Candidate: candidate.result(0)}
	result.compareTests()
	if result.Passed || result.Candidate.Outcome != "baseline_tests_missing" || !slices.Equal(result.MissingBaselineTests, []string{"example.TestBaseline"}) {
		t.Fatal(result)
	}
}

func TestVerifierKeepsLateFailureDiagnostics(t *testing.T) {
	log := verificationLog{text: cappedOutput{limit: 64 << 10}}
	log.appendText([]byte("begin log\n"))
	for range 80 {
		log.appendText([]byte(strings.Repeat("a", 1024)))
	}
	log.appendText([]byte("late failing assertion"))
	out := log.result(1).Output
	if !strings.HasPrefix(out, "begin log") || !strings.HasSuffix(out, "late failing assertion") || !strings.Contains(out, "[verifier output truncated]") {
		t.Fatal("lost bounded log context")
	}
}

func TestWorkspaceGuardsPortablePathsAndBaselineTests(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	for _, p := range []string{"../escape", "/tmp/file", "dir/../../escape", ".git", "dir/.Git/config", "file:stream", "dir\\file", "dir/.. /x", "aux.txt", "git~1/config", ".gitignore", "ignored/file", "sample_test.go", "SAMPLE_TEST.GO", "sample.go\x00"} {
		if err := e.Write(ctx, w.ID, p, "attempt"); err == nil {
			t.Errorf("accepted %q", p)
		}
	}
	if err := e.Remove(ctx, w.ID, "sample_test.go"); err == nil {
		t.Fatal("removed baseline test")
	}
	if err := e.Write(ctx, w.ID, "new_test.go", "package sample"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Prepare(ctx, "../elsewhere", "HEAD"); err == nil {
		t.Fatal("unconfined workspace ID")
	}
	nested := e
	nested.StateRoot = filepath.Join(e.Repository, "nested")
	if _, err := nested.Prepare(ctx, "nested", ""); err == nil {
		t.Fatal("state location within primary checkout")
	}
	if err := os.Link(filepath.Join(e.Repository, "sample.go"), filepath.Join(e.StateRoot, "workspaces", w.ID, "tree", "linked.go")); err == nil {
		original, err := os.ReadFile(filepath.Join(e.Repository, "sample.go"))
		if err != nil {
			t.Fatal(err)
		}
		if err = e.Write(ctx, w.ID, "linked.go", "replacement"); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(e.Repository, "sample.go"))
		if err != nil || string(got) != string(original) {
			t.Fatal("wrote through a hard link", err)
		}
	}
}

func TestRejectWorkspaceSymlinkTraversal(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	tree := filepath.Join(e.StateRoot, "workspaces", w.ID, "tree")
	if err := os.Symlink(e.Repository, filepath.Join(tree, "external")); err != nil {
		t.Skip("host cannot create symlinks", err)
	}
	if err := e.Write(ctx, w.ID, "external/new.go", "escaped"); err == nil {
		t.Fatal("write through directory symlink")
	}
	if _, err := e.Read(ctx, w.ID, "external/sample.go"); err == nil {
		t.Fatal("read through directory symlink")
	}
	if err := e.Remove(ctx, w.ID, "external/sample.go"); err == nil {
		t.Fatal("remove through directory symlink")
	}
	if _, err := os.Stat(filepath.Join(e.Repository, "new.go")); !os.IsNotExist(err) {
		t.Fatal("primary checkout was touched", err)
	}
}

func TestComparisonUsesSameAddedRegressionOnBothRevisions(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	test := "package sample\nimport \"testing\"\nfunc TestValue(t *testing.T){ if Value()!=2 {t.Fatalf(\"got %d\",Value())} }\n"
	if err := e.Write(ctx, w.ID, "regression_test.go", test); err != nil {
		t.Fatal(err)
	}
	if err := e.Write(ctx, w.ID, "sample.go", "package sample\nfunc Value() int {return 2}\n"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	tree, tests, err := e.comparisonTree(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tests, []string{"regression_test.go"}) {
		t.Fatal(tests)
	}
	if execGit(t, e, e.Repository, "show", tree+":regression_test.go") != strings.TrimSpace(test) {
		t.Fatal("regression absent from comparison")
	}
	if execGit(t, e, e.Repository, "show", tree+":sample.go") != execGit(t, e, e.Repository, "show", w.BaseCommit+":sample.go") {
		t.Fatal("comparison contains candidate implementation")
	}
	if execGit(t, e, e.Repository, "status", "--porcelain") != "" {
		t.Fatal("comparison altered primary index")
	}
}

func TestConcurrentWorkspaceChangesRemainReadable(t *testing.T) {
	ctx := context.Background()
	e := newMaintenanceFixture(t)
	w := prepareFixture(t, e)
	var wg sync.WaitGroup
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.Write(ctx, w.ID, name, name); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	diff, err := e.Diff(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		if !strings.Contains(diff, name) {
			t.Errorf("lost %s", name)
		}
	}
}

func TestVerifierRejectsMissingImage(t *testing.T) {
	e := newMaintenanceFixture(t)
	e.Verification = VerificationProfile{Command: []string{"go", "test", "./..."}, Image: "--invalid-option"}
	if err := e.CheckVerifier(context.Background()); err == nil {
		t.Fatal("expected invalid verifier")
	}
}

// Opt in with an operator-prepared Linux image; candidate code runs only in Docker.
func TestIsolatedDockerRegressionComparison(t *testing.T) {
	image := os.Getenv("POLIS_TEST_MAINTENANCE_IMAGE")
	if image == "" {
		t.Skip("set POLIS_TEST_MAINTENANCE_IMAGE to a prepared Linux Go image")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatal(err)
	}
	e := newBackendFixture(t)
	e.Verification = VerificationProfile{Image: image, Command: []string{"go", "test", "-json", "-count=1", "./..."}, Timeout: 3 * time.Minute}
	// A locally broken, uncommitted file cannot influence the baseline, become
	// part of the candidate, or be overwritten by the employee.
	dirty := "deliberately unbuildable pending maintainer change"
	if err := os.WriteFile(filepath.Join(e.Repository, "internal/sample/sample.go"), []byte(dirty), 0644); err != nil {
		t.Fatal(err)
	}
	w := prepareFixture(t, e)
	ctx := context.Background()
	if err := e.Write(ctx, w.ID, "internal/sample/regression_test.go", "package sample\nimport \"testing\"\nfunc TestValue(t *testing.T){if Value()!=2 {t.Fatal(\"regression\")}}"); err != nil {
		t.Fatal(err)
	}
	if err := e.Write(ctx, w.ID, "internal/sample/sample.go", "package sample\nfunc Value() int {return 2}"); err != nil {
		t.Fatal(err)
	}
	result, err := e.Verify(ctx, w.ID)
	if err != nil || !result.Passed || result.Candidate.ExitCode != 0 || result.Baseline.Outcome != "test_failed" || result.Baseline.TestsFailed != 1 || result.Candidate.TestsPassed != 2 || !strings.Contains(result.Baseline.Output, "regression") {
		t.Fatal(result, err)
	}
	if !slices.Equal(result.RepairedTests, []string{"sample/internal/sample.TestValue"}) {
		t.Fatal(result.RepairedTests)
	}
	report, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.CheckPromotion(ctx, result.BaseCommit, result.CandidateCommit, result.Diff, string(report), false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(e.Repository, "internal/sample/sample.go"))
	if err != nil || string(raw) != dirty {
		t.Fatal("working checkout changed", err)
	}
}
