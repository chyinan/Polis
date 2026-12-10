package kernel

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"polis/internal/core"
)

func TestContinuousEvolutionInspectionAndTrialRecovery(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	root := t.TempDir()
	k, err := Open(ctx, dsn, root)
	must(t, err)
	defer func() { k.Close() }()
	scope := provisionTestSelfEvolutionCompany(t, k)
	id := scope.company
	base := strings.Repeat("a", 40)
	if _, err = k.SetEvolution(ctx, id, true, base, "without-manager"); !errors.Is(err, core.Conflict) {
		t.Fatalf("manager required: %v", err)
	}
	_, err = k.pool.Exec(ctx, "UPDATE employees SET manager_id='emp-planning' WHERE company_id=$1 AND id='emp-backend'", id)
	must(t, err)
	_, err = k.SetMaintenanceAutomation(ctx, id, true, "activate-daily")
	must(t, err)
	enable := func(enabled bool, key string) EvolutionState {
		t.Helper()
		s, err := k.SetEvolution(ctx, id, enabled, base, key)
		must(t, err)
		return s
	}
	enable(true, "opt-in")
	if _, err = k.SetMaintenanceAutomation(ctx, id, true, "conflict-daily"); !errors.Is(err, core.Conflict) {
		t.Fatalf("daily also active: %v", err)
	}
	claimCase := func() *MaintenanceAutomationClaim {
		t.Helper()
		claimed, err := k.ClaimAutomaticMaintenance(ctx, id)
		must(t, err)
		return claimed
	}
	first := claimCase()
	if first == nil || !first.Evolution || claimCase() != nil {
		t.Fatal("missing unique proactive dispatch")
	}
	initial, err := k.PrepareMaintenanceMission(ctx, id, first.CaseID, core.EmployeeBackendID, base, "prepare-inspection")
	must(t, err)
	if initial.Category != "evolution" || !initial.IsEvolution {
		t.Fatalf("wrong case %+v", initial)
	}
	_, err = k.TXStartMissionCommand(ctx, scope, initial.MissionID, "start-inspection")
	must(t, err)
	worker, err := k.TXPrepareProductTask(ctx, scope, initial.MissionID, "Inspect", "prepare-inspection-worker")
	must(t, err)
	var planner string
	must(t, k.pool.QueryRow(ctx, "SELECT id FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_phase='plan'", id, worker.ID).Scan(&planner))
	plan, err := k.taskByID(ctx, scope, planner)
	must(t, err)
	must(t, k.FinishAutomaticMaintenance(ctx, id, *first, "started", "started"))
	enable(false, "pause")
	if _, err = k.TXNewProductProviderWorkerWithToolBudget(ctx, scope, plan.ID, "test", 16); !errors.Is(err, core.Denied) {
		t.Fatalf("paused supervisor start: %v", err)
	}
	enable(true, "resume")
	b, p := startMaintenanceTaskWorker(t, k, scope, plan)
	must(t, k.FinishEvolutionInspectionForWorker(ctx, b, first.CaseID, "Checked handover ordering.", "no-change"))
	stopProductDeliveryWorker(t, k, b, p)
	initial, err = k.GetMaintenanceCase(ctx, id, initial.ID)
	must(t, err)
	if initial.Status != "no_change" || initial.InspectionSummary == "" || initial.MissionState != "succeeded" || claimCase() != nil {
		t.Fatal("no-change cooldown or closure missing")
	}
	manual, err := k.CreateMaintenanceCase(ctx, id, "Urgent request", "Investigate a specific issue", "manual")
	must(t, err)
	second := claimCase()
	if second == nil || second.CaseID != manual.ID || !second.Evolution {
		t.Fatal("operator request did not interrupt idle wait")
	}
	must(t, k.FinishAutomaticMaintenance(ctx, id, *second, "failed", "provider_unavailable"))
	state, err := k.GetEvolution(ctx, id)
	must(t, err)
	if state.Failures != 1 || state.NextAttemptAt == nil || state.NextAttemptAt.Before(time.Now()) || claimCase() != nil {
		t.Fatalf("failed attempt %+v", state)
	}
	enable(true, "retry-now")
	second = claimCase()
	if second == nil || second.CaseID != manual.ID {
		t.Fatal("failed preflight lost request")
	}
	manual, err = k.PrepareMaintenanceMission(ctx, id, manual.ID, core.EmployeeBackendID, base, "prepare-request")
	must(t, err)
	must(t, k.FinishAutomaticMaintenance(ctx, id, *second, "started", "started"))
	// Start at the manager-reviewed boundary; the Workbench integration executes
	// the actual manager and employee tools. This test exercises trial leases.
	sha := strings.Repeat("b", 40)
	_, err = k.pool.Exec(ctx, `UPDATE maintenance_cases SET candidate_commit=$3,reviewed_commit=$3,revision=1,test_evidence='passed',
diff='+fix',passed=true,status='approved' WHERE company_id=$1 AND id=$2`, id, manual.ID, sha)
	must(t, err)
	_, err = k.pool.Exec(ctx, "UPDATE missions SET state='succeeded' WHERE company_id=$1 AND id=$2", id, manual.MissionID)
	must(t, err)
	if claimCase() != nil {
		t.Fatal("new work while promotion pending")
	}
	trial, err := k.ClaimEvolutionTrial(ctx, id)
	must(t, err)
	if trial == nil || trial.CaseID != manual.ID || trial.BaseCommit != base || trial.Revision != 1 {
		t.Fatalf("trial %+v", trial)
	}
	if again, err := k.ClaimEvolutionTrial(ctx, id); err != nil || again != nil {
		t.Fatalf("concurrent trial claim %+v %v", again, err)
	}
	if _, err = k.TXArchiveCompany(ctx, id, "archive-during-trial"); !errors.Is(err, core.Conflict) {
		t.Fatalf("archived during trial: %v", err)
	}
	state, err = k.FinishEvolutionTrial(ctx, id, manual.ID, sha, trial.LeaseID, false, "trial_database_failed")
	must(t, err)
	if state.PendingCaseID != manual.ID || state.BaseCommit != base || state.LatestReason != "trial_database_failed" || state.Failures < 1 {
		t.Fatalf("infrastructure failure lost the reviewed candidate: %+v", state)
	}
	k.Close()
	k, err = Open(ctx, dsn, root)
	must(t, err)
	if again, err := k.ClaimEvolutionTrial(ctx, id); err != nil || again != nil || claimCase() != nil {
		t.Fatalf("ignored persisted backoff: %+v %v", again, err)
	}
	enable(true, "infra-ready")
	trial, err = k.ClaimEvolutionTrial(ctx, id)
	must(t, err)
	if trial == nil || trial.CandidateCommit != sha || trial.CaseID != manual.ID {
		t.Fatal("retried another version")
	}
	enable(false, "pause-trial")
	enable(true, "resume-trial")
	if _, err = k.FinishEvolutionTrial(ctx, id, manual.ID, sha, trial.LeaseID, true, ""); !errors.Is(err, core.Conflict) {
		t.Fatalf("pre-pause trial still usable: %v", err)
	}
	trial, err = k.ClaimEvolutionTrial(ctx, id)
	must(t, err)
	k.Close()
	k, err = Open(ctx, dsn, root)
	must(t, err)
	recovered, err := k.ClaimEvolutionTrial(ctx, id)
	must(t, err)
	if recovered == nil || recovered.LeaseID == trial.LeaseID {
		t.Fatal("restart did not refresh lease")
	}
	if _, err = k.FinishEvolutionTrial(ctx, id, manual.ID, sha, trial.LeaseID, true, ""); !errors.Is(err, core.Conflict) {
		t.Fatalf("old controller lease accepted: %v", err)
	}
	state, err = k.FinishEvolutionTrial(ctx, id, manual.ID, sha, recovered.LeaseID, true, "")
	must(t, err)
	if state.BaseCommit != sha || state.BaseCaseID != manual.ID || state.PendingCaseID != "" || state.Failures != 0 {
		t.Fatalf("bad promotion %+v", state)
	}
	enable(true, "next-cycle")
	next := claimCase()
	if next == nil {
		t.Fatal("no next generation")
	}
	c, err := k.GetMaintenanceCase(ctx, id, next.CaseID)
	must(t, err)
	if c.Title == initial.Title || !strings.Contains(c.Description, initial.InspectionSummary) {
		t.Fatalf("inspection failed to use recent context: %s", c.Description)
	}
	if _, err = k.PrepareMaintenanceMission(ctx, id, c.ID, core.EmployeeBackendID, base, "obsolete"); !errors.Is(err, core.Conflict) {
		t.Fatalf("obsolete generation: %v", err)
	}
	_, err = k.PrepareMaintenanceMission(ctx, id, c.ID, core.EmployeeBackendID, sha, "promoted-base")
	must(t, err)
}

func TestContinuousEvolutionIdenticalManagerReturns(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	for _, decision := range []string{"revise", "approve"} {
		t.Run(decision, func(t *testing.T) {
			ctx := context.Background()
			k, err := Open(ctx, dsn, t.TempDir())
			must(t, err)
			defer k.Close()
			s := provisionTestSelfEvolutionCompany(t, k)
			base, sha := strings.Repeat("a", 40), strings.Repeat("b", 40)
			c, err := k.CreateMaintenanceCase(ctx, s.company, "Review", "Check the correction", "create")
			must(t, err)
			c, err = k.PrepareMaintenanceMission(ctx, s.company, c.ID, core.EmployeeBackendID, base, "prepare")
			must(t, err)
			_, err = k.TXStartMissionCommand(ctx, s, c.MissionID, "start")
			must(t, err)
			task, err := k.TXPrepareProductTask(ctx, s, c.MissionID, "Review", "task")
			must(t, err)
			_, err = k.pool.Exec(ctx, "UPDATE employees SET manager_id='emp-planning' WHERE company_id=$1 AND id=$2", s.company, task.Owner)
			must(t, err)
			_, err = k.SetEvolution(ctx, s.company, true, base, "enable")
			must(t, err)
			for i, action := range []string{"revise", decision} {
				// An identical tree can have a new commit ID after re-verification.
				if i == 1 && action == "revise" {
					sha = strings.Repeat("c", 40)
				}
				_, err = k.pool.Exec(ctx, "UPDATE tasks SET state='candidate' WHERE company_id=$1 AND id=$2", s.company, task.ID)
				must(t, err)
				_, err = k.pool.Exec(ctx, `UPDATE maintenance_cases SET is_evolution=true,status='candidate',candidate_commit=$3,
diff='+the same code',revision=revision+1,passed=true,test_evidence='validated' WHERE company_id=$1 AND id=$2`, s.company, c.ID, sha)
				must(t, err)
				task, err = k.taskByID(ctx, s, task.ID)
				must(t, err)
				must(t, k.enqueueManagerReview(ctx, s, task))
				var reviewID string
				must(t, k.pool.QueryRow(ctx, `SELECT id FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase='review'`, s.company, task.ID, task.Generation).Scan(&reviewID))
				review, err := k.taskByID(ctx, s, reviewID)
				must(t, err)
				if action == "approve" {
					// Manager approval requires completed specialist approvals.
					_, err = k.pool.Exec(ctx, `UPDATE tasks SET state='completed',plan=jsonb_build_object('decision','approve') WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase IN ('impact','acceptance')`, s.company, task.ID, task.Generation)
					must(t, err)
				}
				tx, err := k.pool.Begin(ctx)
				must(t, err)
				defer tx.Rollback(ctx)
				must(t, k.handleManagerSubmission(ctx, tx, s, review, []byte(`{"decision":"`+action+`","instructions":"Reviewed the same change"}`)))
				must(t, tx.Commit(ctx))
			}
			c, err = k.GetMaintenanceCase(ctx, s.company, c.ID)
			must(t, err)
			state, err := k.GetEvolution(ctx, s.company)
			must(t, err)
			if state.BaseCommit != base || c.InspectionSummary != "Reviewed the same change" {
				t.Fatalf("lost baseline or decision: %+v", c)
			}
			if decision == "approve" {
				if c.Status != "approved" || state.PendingCaseID != c.ID || c.ReviewedCommit != sha {
					t.Fatal("second review could not accept unchanged code")
				}
			} else if c.Status != "failed" || c.MissionState != "cancelled" || state.LatestReason != "review_repeated" || state.Failures != 1 || state.PendingCaseID != "" {
				t.Fatalf("repeat return was not closed: %+v %+v", c, state)
			}
		})
	}
}
