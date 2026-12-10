package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"polis/internal/core"
	"polis/internal/maintenance"
	"polis/internal/taskvalidation"
)

func TestAutonomousReviewRequiresAllPatchPages(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	must(t, err)
	defer k.Close()
	s := provisionTestSelfEvolutionCompany(t, k)
	c, err := k.CreateMaintenanceCase(ctx, s.company, "Review example", "Inspect the change.", "create")
	must(t, err)
	base, commit := strings.Repeat("a", 40), strings.Repeat("b", 40)
	c, err = k.PrepareMaintenanceMission(ctx, s.company, c.ID, core.EmployeeBackendID, base, "assign")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, s, c.MissionID, "start")
	must(t, err)
	parent, err := k.TXPrepareProductTask(ctx, s, c.MissionID, "Review", "task")
	must(t, err)
	// Seed a verified two-page patch. Exercise real review dispatch, page
	// receipts, workspace validation and submission with a live session.
	_, err = k.pool.Exec(ctx, "UPDATE employees SET manager_id='emp-planning' WHERE company_id=$1 AND id=$2", s.company, parent.Owner)
	must(t, err)
	_, err = k.SetEvolution(ctx, s.company, true, base, "enable")
	must(t, err)
	_, err = k.pool.Exec(ctx, "UPDATE tasks SET state='candidate' WHERE company_id=$1 AND id=$2", s.company, parent.ID)
	must(t, err)
	_, err = k.pool.Exec(ctx, `UPDATE maintenance_cases SET status='candidate',is_evolution=true,revision=1,passed=true,candidate_commit=$3,diff=$4,test_evidence='validated' WHERE company_id=$1 AND id=$2`, s.company, c.ID, commit, strings.Repeat("+", evidencePageBytes+1))
	must(t, err)
	must(t, k.enqueueManagerReview(ctx, s, parent))
	// Manager approval requires completed specialist approvals.
	_, err = k.pool.Exec(ctx, `UPDATE tasks SET state='completed',plan=jsonb_build_object('decision','approve') WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase IN ('impact','acceptance')`, s.company, parent.ID, parent.Generation)
	must(t, err)
	var id string
	must(t, k.pool.QueryRow(ctx, "SELECT id FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_phase='review'", s.company, parent.ID).Scan(&id))
	review, err := k.taskByID(ctx, s, id)
	must(t, err)
	b, p := startMaintenanceTaskWorker(t, k, s, review)
	defer stopProductDeliveryWorker(t, k, b, p)
	c, err = k.GetMaintenanceCase(ctx, s.company, c.ID)
	must(t, err)
	tools := EmployeeTools{Kernel: k, Binding: b, ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{Case: c, SupervisorPhase: "review"}}
	_, err = k.TXReplaceAtRevision(ctx, b, "decision", b.WorkspaceDigest(), b.WorkspaceRevision(), `{"decision":"approve","instructions":"Compared both versions."}`)
	must(t, err)
	_, _, err = k.TXProductWorkspaceCheck(ctx, b, "check")
	must(t, err)
	for _, offset := range []int{0, evidencePageBytes} {
		if r := tools.Call(ctx, "task_submit", fmt.Sprintf("early-%d", offset), []byte("{}")); r.Error == "" {
			t.Fatalf("approved before receiving offset %d", offset)
		}
		args := []byte(fmt.Sprintf(`{"section":"diff","offset":%d}`, offset))
		if r := tools.Call(ctx, "repository_evidence", fmt.Sprintf("read-%d", offset), args); r.Error != "" {
			t.Fatalf("read patch: %+v", r)
		}
	}
	if r := tools.Call(ctx, "task_submit", "reviewed", []byte("{}")); r.Error != "" {
		t.Fatalf("approve: %+v", r)
	}
	c, err = k.GetMaintenanceCase(ctx, s.company, c.ID)
	must(t, err)
	if c.Status != "approved" || c.ReviewedCommit != commit || c.InspectionSummary != "Compared both versions." {
		t.Fatal("missing review for exact commit")
	}
}

func TestSupervisorCanReadLargeEvidenceWithoutOversizedHandover(t *testing.T) {
	diff := strings.Repeat("改进", 80000)
	commit := strings.Repeat("a", 40)
	tools := &MaintenanceEmployeeTools{SupervisorPhase: "review", Case: MaintenanceCase{Evidence: MaintenanceCandidateEvidence{
		CandidateCommit: commit, Diff: diff, TestEvidence: "verified tests",
	}}}
	legacy := "work order\nCandidate " + commit + "\n" + diff + "\nverified tests"
	prompt := tools.ReviewPrompt(legacy)
	if len(prompt) > 1024 || !strings.Contains(prompt, "repository_evidence") || strings.Count(prompt, "verified tests") != 1 {
		t.Fatal("legacy review note duplicated or omitted evidence")
	}
	var full strings.Builder
	for offset := 0; ; {
		page, err := pageOfEvidence(diff, offset)
		if err != nil || !utf8.ValidString(page.Text) || len(page.Text) > evidencePageBytes {
			t.Fatalf("offset %d: %v", offset, err)
		}
		full.WriteString(page.Text)
		if page.NextOffset == 0 {
			break
		}
		if page.NextOffset <= offset {
			t.Fatal("cursor did not advance")
		}
		offset = page.NextOffset
	}
	if full.String() != diff {
		t.Fatal("lost evidence during paging")
	}
	if _, err := pageOfEvidence(diff, 1); err == nil {
		t.Fatal("accepted a split code point")
	}
	employee := EmployeeTools{Maintenance: tools, ProductSurface: true}
	for _, command := range []string{"repository_edit", "repository_write", "repository_remove", "repository_verify"} {
		if _, err := employee.call(context.Background(), command, "claim", []byte(`{}`)); err != core.Denied {
			t.Fatalf("supervisor %s: %v", command, err)
		}
	}
}

func TestMaintenanceEmployeeRepositoryAccess(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	must(t, err)
	defer k.Close()
	scope := provisionTestSelfEvolutionCompany(t, k)
	c, err := k.CreateMaintenanceCase(ctx, scope.company, "Fix test", "Update the sample document.", "create")
	must(t, err)
	engine := maintenance.Engine{Repository: t.TempDir(), StateRoot: t.TempDir()}
	path := filepath.Join(engine.Repository, "document.txt")
	must(t, os.WriteFile(path, []byte("original\n"), 0600))
	for _, args := range [][]string{{"init", "-q"}, {"add", "document.txt"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "baseline"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = engine.Repository
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git setup: %v: %s", err, out)
		}
	}
	w, err := engine.Prepare(ctx, c.WorkspaceID(), "HEAD")
	must(t, err)
	contract := &taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{"done"}}
	m, err := k.TXCreateMissionGoalWithAcceptance(ctx, scope, "Repair", "Fix document", contract, "mission")
	must(t, err)
	_, err = k.BindMaintenanceMission(ctx, scope.company, c.ID, m.ID, core.EmployeeBackendID, w.BaseCommit, "bind")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, scope, m.ID, "start")
	must(t, err)
	b, p := startMaintenanceTestWorker(t, k, scope, m.ID)
	tools := EmployeeTools{Kernel: k, Binding: b, ProductSurface: true}
	args := []byte(`{"path":"document.txt","before":"original","after":"changed"}`)
	if r := tools.Call(ctx, "repository_edit", "ordinary", args); r.Error != string(core.Denied) {
		t.Fatalf("ordinary employee invoked a repository tool: %+v", r)
	}
	tools.Maintenance = &MaintenanceEmployeeTools{Case: c, Engine: engine}
	if r := tools.Call(ctx, "repository_edit", "change", args); r.Error != "" {
		t.Fatalf("authorized edit failed: %+v", r)
	}
	if r := tools.Call(ctx, "repository_read", "read", []byte(`{"path":"document.txt"}`)); r.Error != "" || r.Data != "changed\n" {
		t.Fatalf("candidate content = %+v", r)
	}
	original, err := os.ReadFile(path)
	must(t, err)
	if string(original) != "original\n" {
		t.Fatal("the source checkout changed")
	}
	if r := tools.Call(ctx, "task_submit", "text-only", []byte("{}")); r.Error != "MAINTENANCE_CHECK_REQUIRED" {
		t.Fatalf("text-only submission = %+v", r)
	}
	// This fixture has no configured verifier. An actual failed verification
	// must preserve a reviewable patch and never publish a passing candidate.
	if r := tools.Call(ctx, "repository_verify", "verify", []byte("{}")); r.Error != "" {
		t.Fatalf("verification failed to persist its outcome: %+v", r)
	}
	c, err = k.GetMaintenanceCase(ctx, scope.company, c.ID)
	must(t, err)
	if c.Status != "verification_failed" || c.Evidence.Passed || c.Evidence.BaseCommit != w.BaseCommit ||
		c.Evidence.CandidateCommit == "" || !strings.Contains(c.Evidence.Diff, "+changed") || !json.Valid([]byte(c.Evidence.TestEvidence)) {
		t.Fatalf("case evidence = %+v", c.Evidence)
	}
	stopProductDeliveryWorker(t, k, b, p)
	if r := tools.Call(ctx, "repository_remove", "stopped", []byte(`{"path":"document.txt"}`)); r.Error == "" {
		t.Fatalf("stopped worker changed its checkout: %+v", r)
	}
}
