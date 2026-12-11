package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newBackendFixture(t *testing.T) Engine {
	t.Helper()
	e := newMaintenanceFixture(t)
	if err := os.MkdirAll(filepath.Join(e.Repository, "internal/sample"), 0755); err != nil {
		t.Fatal(err)
	}
	execGit(t, e, e.Repository, "mv", "sample.go", "sample_test.go", "internal/sample")
	execGit(t, e, e.Repository, "commit", "-qm", "backend package")
	e.Verification.Command = []string{"go", "test", "-json", "-count=1", "./internal/sample"}
	return e
}

func TestReviewerSeesPinnedSourceAfterWorkerChanges(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	const name = "internal/sample/sample.go"
	if err := e.Edit(ctx, w.ID, name, "return 1", "return 2"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Edit(ctx, w.ID, name, "return 2", "return 3"); err != nil {
		t.Fatal(err)
	}
	pinned, err := e.ReadRevision(ctx, c.CandidateCommit, name)
	if err != nil || !strings.Contains(pinned, "return 2") {
		t.Fatal(pinned, err)
	}
	files, err := e.ListRevision(ctx, c.CandidateCommit, "internal/sample")
	if err != nil || len(files) != 2 || files[0].Name != "sample.go" {
		t.Fatal(files, err)
	}
	matches, err := e.SearchRevision(ctx, c.CandidateCommit, "internal", "Value() int { return 2")
	if err != nil || len(matches) != 1 || matches[0].Line != 2 || matches[0].Path != name {
		t.Fatal(matches, err)
	}
	if _, err := e.ReadRevision(ctx, "HEAD", name); err == nil {
		t.Fatal("accepted a moving revision")
	}
	if _, err := e.SearchRevision(ctx, c.CandidateCommit, ".git", "config"); err == nil {
		t.Fatal("searched a protected path")
	}
}

func TestPromotionBindsRecordedEvidenceAndOrigin(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	if err := e.Edit(ctx, w.ID, "internal/sample/sample.go", "return 1", "return 2"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := e.candidateDiff(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	tree, tests, err := e.comparisonTree(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	pass := VerificationRun{Outcome: "passed", TestsPassed: 1}
	receipt := VerificationResult{BaseCommit: c.BaseCommit, CandidateCommit: c.CandidateCommit, BaselineTree: tree, RegressionTests: tests, Command: e.Verification.Command, Image: "sha256:" + strings.Repeat("a", 64), Baseline: pass, Candidate: pass, Passed: true}
	check := func(d string, requested bool) error {
		raw, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		return e.CheckPromotion(ctx, c.BaseCommit, c.CandidateCommit, d, string(raw), requested)
	}
	if err := check(diff, true); err != nil {
		t.Fatal(err)
	}
	if err := check(diff, false); !errors.Is(err, ErrInsufficientRegressionEvidence) {
		t.Fatal(err)
	}
	receipt.Baseline = VerificationRun{Outcome: "build_failed", ExitCode: 1}
	if err := check(diff, false); !errors.Is(err, ErrInsufficientRegressionEvidence) {
		t.Fatal("compile failure counted as behavior change", err)
	}
	receipt.Baseline = pass
	if err := check("different patch", true); err == nil {
		t.Fatal("changed patch accepted")
	}
	receipt.BaselineTree = c.BaseCommit
	if err := check(diff, true); err == nil {
		t.Fatal("different comparison inputs accepted")
	}
	receipt.BaselineTree = tree
	receipt.CandidateCommit = c.BaseCommit
	if err := check(diff, true); err == nil {
		t.Fatal("different candidate accepted")
	}
	receipt.CandidateCommit = c.CandidateCommit
	execGit(t, e, e.Repository, "update-ref", "refs/polis/maintenance/"+c.CandidateCommit, c.BaseCommit)
	if err := check(diff, true); err == nil {
		t.Fatal("redirected candidate ref accepted")
	}
}

func TestAutomaticBackendScopeRejectsChurnAndUncoveredCode(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	for _, tc := range []struct {
		name, source string
		expected     error
	}{
		{"internal/sample/sample.go", "// extra comment\npackage sample\n\nfunc Value( )int{\n return 1\n}\n", ErrIneligibleChange},
		{"internal/sample/add_test.go", "package sample", ErrIneligibleChange},
		{"internal/other/feature.go", "package other\nfunc Value()int{return 2}", ErrVerificationCoverage},
		{"db/migrations/change.sql", "SELECT 1", nil},
		{"desktop/src-tauri/src/extra.rs", "fn main() {}\n", ErrIneligibleChange},
		{"scripts/extra.ps1", "Write-Host ok\n", ErrIneligibleChange},
	} {
		if err := e.Write(ctx, w.ID, tc.name, tc.source); err != nil {
			t.Fatal(err)
		}
		c, err := e.Snapshot(ctx, w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"}); !errors.Is(err, tc.expected) {
			t.Errorf("%s returned %v", tc.name, err)
		}
		if tc.name != "internal/sample/sample.go" {
			if err = e.Remove(ctx, w.ID, tc.name); err != nil {
				t.Fatal(err)
			}
		}
	}
}
