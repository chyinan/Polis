package kernel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"polis/internal/core"
	"polis/internal/runner"
	"polis/internal/taskvalidation"
)

func TestMaintenanceVerificationEvidence(t *testing.T) {
	base, candidate := strings.Repeat("a", 40), strings.Repeat("b", 40)
	e := MaintenanceCandidateEvidence{BaseCommit: base, CandidateCommit: candidate, Passed: true, TestEvidence: "test passed", Diff: "+fix"}
	if !validMaintenanceEvidence(e) {
		t.Fatal("valid candidate rejected")
	}
	e.CandidateCommit = base
	if validMaintenanceEvidence(e) {
		t.Fatal("unchanged checkout accepted")
	}
	e.CandidateCommit, e.Passed = " ", false
	if validMaintenanceEvidence(e) {
		t.Fatal("malformed commit accepted")
	}
	e.CandidateCommit = ""
	if !validMaintenanceEvidence(e) {
		t.Fatal("failed verification should retain diagnostics without a commit")
	}
	if maintenanceTurnFailure("failed", "cancelled") != "" || maintenanceTurnFailure("completed", "end_turn") != "" {
		t.Fatal("ordinary cancellation or completion opened an incident")
	}
	if maintenanceRuntimeFailure("provider_initialization", map[string]any{"failure_category": "context_cancelled"}) != "" ||
		maintenanceRuntimeFailure("provider_initialization", map[string]any{"failure_category": "private error string"}) != "provider_initialization" {
		t.Fatal("invalid initialization failure classification")
	}
}

func startMaintenanceTestWorker(t *testing.T, k *Kernel, scope Scope, mission string) (Binding, *runner.Process) {
	t.Helper()
	ctx := context.Background()
	task, err := k.TXPrepareProductTask(ctx, scope, mission, "Check the harness", "task-"+mission)
	must(t, err)
	return startMaintenanceTaskWorker(t, k, scope, task)
}

func startMaintenanceTaskWorker(t *testing.T, k *Kernel, scope Scope, task Task) (Binding, *runner.Process) {
	t.Helper()
	ctx := context.Background()
	b, err := k.TXNewProductProviderWorkerWithToolBudget(ctx, scope, task.ID, "offline/maintenance", 40)
	must(t, err)
	cmd := []string{"/bin/sleep", "60"}
	if runtime.GOOS == "windows" {
		cmd = []string{filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe"), "-n", "60", "127.0.0.1"}
	}
	p, err := runner.Start(b.session, cmd, nil)
	must(t, err)
	t.Cleanup(func() { _, _ = p.Stop() })
	must(t, k.TXAttachWorker(ctx, b, p))
	must(t, k.TXValidateWorker(ctx, b))
	must(t, k.TXActivateWorker(ctx, b, "offline"))
	return b, p
}

func TestMaintenanceIntakeAndVerification(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	must(t, err)
	defer k.Close()
	scope := provisionTestSelfEvolutionCompany(t, k)
	contract := &taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{"done"}}
	newMission := func(key string) string {
		t.Helper()
		r, err := k.TXCreateMissionGoalWithAcceptance(ctx, scope, key, "Check the harness", contract, key)
		must(t, err)
		return r.ID
	}
	business := newMission("business")
	_, err = k.TXStartMissionCommand(ctx, scope, business, "start-business")
	must(t, err)
	b, p := startMaintenanceTestWorker(t, k, scope, business)
	for _, key := range []string{"failure-1", "failure-1", "failure-2"} {
		_, err = k.TXRecordProviderTerminal(ctx, b, "inconclusive", "transport_failure", nil, key)
		must(t, err)
	}
	list, err := k.ListMaintenanceCases(ctx, scope.company)
	must(t, err)
	if len(list) != 1 || list[0].Occurrences != 2 || list[0].LastObservationID == "" || !strings.Contains(list[0].Description, b.task) || !strings.Contains(list[0].Description, list[0].LastObservationID) {
		t.Fatalf("incidents = %+v", list)
	}
	repair, err := k.CreateMaintenanceCase(ctx, scope.company, "Fix timeout", "Reproduce the failing task.", "operator-request")
	must(t, err)
	again, err := k.CreateMaintenanceCase(ctx, scope.company, "Fix timeout", "Reproduce the failing task.", "operator-request")
	must(t, err)
	if again.ID != repair.ID {
		t.Fatal("retried request created another case")
	}
	mission := newMission("repair")
	base, commit := strings.Repeat("a", 40), strings.Repeat("b", 40)
	_, err = k.BindMaintenanceMission(ctx, scope.company, repair.ID, mission, core.EmployeeBackendID, base, "bind")
	must(t, err)
	if _, err = k.TXStartMissionCommand(ctx, scope, mission, "start-repair"); !errors.Is(err, core.Conflict) {
		t.Fatalf("occupied mission slot: %v", err)
	}
	if _, err = k.ClaimMaintenanceCaseForWorker(ctx, b, repair.ID, "claim-business"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("business worker claim: %v", err)
	}
	stopProductDeliveryWorker(t, k, b, p)
	_, err = k.TXCancelMission(ctx, scope, business, "cancel-business")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, scope, mission, "start-repair")
	must(t, err)
	b, p = startMaintenanceTestWorker(t, k, scope, mission)
	_, err = k.ClaimMaintenanceCaseForWorker(ctx, b, repair.ID, "claim-repair")
	must(t, err)
	_, err = k.TXRecordProviderTerminal(ctx, b, "inconclusive", "transport_failure", nil, "repair-failure")
	must(t, err)
	stopProductDeliveryWorker(t, k, b, p)
	must(t, k.RetryMaintenanceWork(ctx, scope.company, repair.ID, "retry"))
	b, p = startMaintenanceTestWorker(t, k, scope, mission)
	defer stopProductDeliveryWorker(t, k, b, p)
	e := MaintenanceCandidateEvidence{BaseCommit: base, TestEvidence: "failed reproduction"}
	failed, err := k.RecordMaintenanceCandidateForWorker(ctx, b, repair.ID, e, "failed-check")
	must(t, err)
	if failed.Status != "verification_failed" || failed.Revision != 1 {
		t.Fatalf("failed check = %+v", failed)
	}
	e.CandidateCommit, e.Passed, e.Diff, e.TestEvidence = commit, true, "+fix", "go test passed"
	if _, err = k.RecordMaintenanceCandidateForWorker(ctx, b, repair.ID, e, "stale-check"); !errors.Is(err, core.Conflict) {
		t.Fatalf("stale verification: %v", err)
	}
	e.ExpectedRevision = 1
	verified, err := k.RecordMaintenanceCandidateForWorker(ctx, b, repair.ID, e, "pass-check")
	must(t, err)
	if verified.Status != "candidate" || verified.Revision != 2 {
		t.Fatalf("candidate = %+v", verified)
	}
	_, err = k.RecordMaintenanceCandidateForWorker(ctx, b, repair.ID, e, "pass-check")
	must(t, err)
	if _, err = k.ClaimMaintenanceCaseForWorker(ctx, b, repair.ID, "another-write"); err == nil {
		t.Fatal("candidate was mutable")
	}
	if _, err = k.ApproveMaintenanceCandidate(ctx, scope.company, repair.ID, base, "stale-approval"); !errors.Is(err, core.Conflict) {
		t.Fatalf("stale approval: %v", err)
	}
	approved, err := k.ApproveMaintenanceCandidate(ctx, scope.company, repair.ID, commit, "approve")
	must(t, err)
	if approved.Status != "approved" || approved.MissionState != "succeeded" {
		t.Fatalf("approval = %+v", approved)
	}
	incident, err := k.GetMaintenanceCase(ctx, scope.company, list[0].ID)
	must(t, err)
	if incident.Occurrences != 2 {
		t.Fatal("maintenance worker recursively opened an incident")
	}
	next := newMission("next-business")
	_, err = k.TXStartMissionCommand(ctx, scope, next, "start-next-business")
	must(t, err)
}
