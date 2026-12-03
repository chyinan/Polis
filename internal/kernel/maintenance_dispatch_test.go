package kernel

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"polis/internal/core"
)

func TestMaintenanceAutomationQuotaAndRecovery(t *testing.T) {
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
	request, err := k.CreateMaintenanceCase(ctx, scope.company, "First request", "Verify a harness repair.", "request-one")
	must(t, err)
	p, err := k.GetMaintenanceAutomation(ctx, scope.company)
	must(t, err)
	if p.Enabled {
		t.Fatal("existing company automatically opted in")
	}
	assertNoClaim := func() {
		t.Helper()
		c, err := k.ClaimAutomaticMaintenance(ctx, scope.company)
		must(t, err)
		if c != nil {
			t.Fatalf("unexpected claim %+v", c)
		}
	}
	assertNoClaim()
	_, err = k.SetMaintenanceAutomation(ctx, scope.company, true, "enable")
	must(t, err)
	conflict, err := k.TXCreateMissionGoal(ctx, scope, "Business", "Keep the mission slot", "business")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, scope, conflict.ID, "start-business")
	must(t, err)
	assertNoClaim()
	_, err = k.TXCancelMission(ctx, scope, conflict.ID, "cancel-business")
	must(t, err)
	const count = 3
	var wg sync.WaitGroup
	results := make(chan *MaintenanceAutomationClaim, count)
	failures := make(chan error, count)
	for n := 0; n < count; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := k.ClaimAutomaticMaintenance(ctx, scope.company)
			results <- c
			failures <- err
		}()
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		must(t, err)
	}
	var original *MaintenanceAutomationClaim
	for c := range results {
		if c != nil {
			if original != nil {
				t.Fatal("two concurrent claim holders")
			}
			original = c
		}
	}
	if original == nil || original.CaseID != request.ID {
		t.Fatalf("missing eligible request: %+v", original)
	}
	must(t, k.FinishAutomaticMaintenance(ctx, scope.company, *original, "deferred", "occupied"))
	first, err := k.ClaimAutomaticMaintenance(ctx, scope.company)
	must(t, err)
	if first == nil || first.RequestID != original.RequestID || first.LeaseID == original.LeaseID {
		t.Fatal("deferred work lost identity")
	}
	mission, err := k.PrepareMaintenanceMission(ctx, scope.company, request.ID, core.EmployeeBackendID, strings.Repeat("a", 40), "prepare")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, scope, mission.MissionID, "start-repair")
	must(t, err)
	b, process := startMaintenanceTestWorker(t, k, scope, mission.MissionID)
	stopProductDeliveryWorker(t, k, b, process)
	k.Close()
	k, err = Open(ctx, dsn, root)
	must(t, err)
	recovered, err := k.ClaimAutomaticMaintenance(ctx, scope.company)
	must(t, err)
	if recovered == nil || recovered.RequestID != first.RequestID || recovered.LeaseID == first.LeaseID || !recovered.HasPriorWorker {
		t.Fatalf("restart did not recognize active repair with previous worker: %+v", recovered)
	}
	if err = k.FinishAutomaticMaintenance(ctx, scope.company, *first, "failed", "dispatch_failed"); !errors.Is(err, core.Conflict) {
		t.Fatalf("obsolete lease = %v", err)
	}
	must(t, k.FinishAutomaticMaintenance(ctx, scope.company, *recovered, "started", "worker_already_started"))
	must(t, k.FinishAutomaticMaintenance(ctx, scope.company, *recovered, "started", "worker_already_started"))
	p, err = k.GetMaintenanceAutomation(ctx, scope.company)
	must(t, err)
	if !p.Enabled || p.LatestCaseID != request.ID || p.LatestMessage != "worker_already_started" || p.LatestState != "started" || p.LatestAttemptAt == nil {
		t.Fatalf("latest dispatch = %+v", p)
	}
	_, err = k.TXCancelMission(ctx, scope, mission.MissionID, "end-repair")
	must(t, err)
	next, err := k.CreateMaintenanceCase(ctx, scope.company, "Second", "Queue until tomorrow.", "request-two")
	must(t, err)
	assertNoClaim()
	// Move the consumed quota into yesterday; the old case is still permanently attempted.
	_, err = k.pool.Exec(ctx, `UPDATE maintenance_cases SET auto_quota_day=(now() AT TIME ZONE 'UTC')::date-1 WHERE company_id=$1 AND id=$2`, scope.company, request.ID)
	must(t, err)
	second, err := k.ClaimAutomaticMaintenance(ctx, scope.company)
	must(t, err)
	if second == nil || second.CaseID != next.ID {
		t.Fatalf("wrong next-day claim %+v", second)
	}
	must(t, k.FinishAutomaticMaintenance(ctx, scope.company, *second, "failed", "service credential detail"))
	p, err = k.SetMaintenanceAutomation(ctx, scope.company, false, "disable")
	must(t, err)
	if p.Enabled || p.LatestMessage != "failed" {
		t.Fatalf("unsafe or incorrect policy %+v", p)
	}
}

func TestMaintenanceRejectsExactCandidate(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	must(t, err)
	defer k.Close()
	scope := provisionTestSelfEvolutionCompany(t, k)
	c, err := k.CreateMaintenanceCase(ctx, scope.company, "Review repair", "Review this exact patch.", "manual")
	must(t, err)
	base, sha := strings.Repeat("a", 40), strings.Repeat("b", 40)
	c, err = k.PrepareMaintenanceMission(ctx, scope.company, c.ID, core.EmployeeBackendID, base, "prepare")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, scope, c.MissionID, "start")
	must(t, err)
	b, process := startMaintenanceTestWorker(t, k, scope, c.MissionID)
	defer stopProductDeliveryWorker(t, k, b, process)
	_, err = k.RecordMaintenanceCandidateForWorker(ctx, b, c.ID, MaintenanceCandidateEvidence{BaseCommit: base, CandidateCommit: sha, Diff: "+candidate", TestEvidence: "PASS", Passed: true}, "verify")
	must(t, err)
	if _, err = k.RejectMaintenanceCandidate(ctx, scope.company, c.ID, base, "reject-stale"); !errors.Is(err, core.Conflict) {
		t.Fatalf("stale rejection = %v", err)
	}
	c, err = k.RejectMaintenanceCandidate(ctx, scope.company, c.ID, sha, "reject")
	must(t, err)
	if c.Status != "rejected" || c.MissionState != "cancelled" || c.TaskState != "cancelled" || c.Evidence.Diff != "+candidate" {
		t.Fatalf("rejected case = %+v", c)
	}
	if _, err = k.ApproveMaintenanceCandidate(ctx, scope.company, c.ID, sha, "late-approval"); !errors.Is(err, core.Conflict) {
		t.Fatalf("approved rejected candidate: %v", err)
	}
	next, err := k.TXCreateMissionGoal(ctx, scope, "Business", "Use freed slot", "business")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, scope, next.ID, "start-business")
	must(t, err)
}
