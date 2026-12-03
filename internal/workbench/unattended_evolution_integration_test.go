package workbench_test

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"polis/internal/control"
	"polis/internal/kernel"
	"polis/internal/maintenance"
)

// Only the ACP decisions are scripted. This exercises the installed trial
// runner, a temporary copy of the actual backend, and disposable databases.
func TestUnattendedEvolution(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("POLIS_TEST_MAINTENANCE_SOURCE") == "" {
		t.Skip("requires the Windows trial runner and a Polis source snapshot")
	}
	testMaintenanceWorkbench(t, true)
}

func checkUnattendedEvolution(t *testing.T, service *control.Service, caseID, initial, employeeLog string, call func(string, string, string, int) []byte) {
	decode := func(body []byte, target any) {
		t.Helper()
		if err := json.Unmarshal(body, target); err != nil {
			t.Fatal(err)
		}
	}
	current := func() kernel.EvolutionState {
		t.Helper()
		var overview control.MaintenanceOverview
		decode(call("GET", "", "", 200), &overview)
		return overview.Evolution
	}
	awaitTrial := func(id, status string) kernel.MaintenanceCase {
		t.Helper()
		for end := time.Now().Add(5 * time.Minute); ; {
			var result kernel.MaintenanceCase
			decode(call("GET", "/"+id, "", 200), &result)
			if result.TrialStatus == status {
				return result
			}
			if log, err := os.ReadFile(employeeLog); err == nil {
				t.Fatalf("scripted employee: %s", log)
			}
			if time.Now().After(end) || result.AutoAttemptStatus == "failed" || result.TrialStatus == "failed" || result.Status == "rejected" {
				t.Fatalf("expected trial %q; case=%+v state=%+v", status, result, current())
			}
			time.Sleep(300 * time.Millisecond)
		}
	}

	if current().Enabled {
		t.Fatal("unattended operation needs an initial opt-in")
	}
	call("POST", "/evolution", `{"enabled":true,"requestId":"enable-evolution"}`, 200)
	dispatch, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); service.RunMaintenanceDispatcher(dispatch) }()
	defer func() { cancel(); <-done }()

	first := awaitTrial(caseID, "promoted")
	promoted := first.Evidence.CandidateCommit
	if promoted == "" || promoted == initial || first.ReviewedCommit != promoted || !first.Evidence.Passed || first.Evidence.BaseCommit != initial {
		t.Fatalf("promotion is missing reviewed source: %+v", first)
	}
	var report maintenance.VerificationResult
	decode([]byte(first.Evidence.TestEvidence), &report)
	if report.Baseline.ExitCode == 0 || report.Candidate.ExitCode != 0 || !strings.Contains(report.Baseline.Output, "TestConflictErrorKeepsMachineCodeAndHumanState") {
		t.Fatalf("missing comparison for initial repair: %+v", report)
	}
	s := current()
	if !s.Enabled || s.BaseCommit != promoted || s.BaseCaseID != first.ID || s.Failures != 0 {
		t.Fatalf("trusted trial did not advance the base: %+v", s)
	}
	t.Logf("trial promoted supervisor-reviewed repair %s from %s", promoted, initial)

	call("POST", "/evolution", `{"enabled":false,"requestId":"pause-evolution"}`, 200)
	if s = current(); s.Enabled || s.BaseCommit != promoted {
		t.Fatalf("pause changed baseline: %+v", s)
	}
	// A package-only green run can hide an incompatible change to callers.
	// The backend trial must catch the missing symbol before advancing again.
	var later kernel.MaintenanceCase
	decode(call("POST", "", `{"title":"Rename the arithmetic contract","description":"Rename the arithmetic contract to ArithmeticContract.","requestId":"rename-contract"}`, 201), &later)
	if later.Status != "queued" || later.MissionID != "" {
		t.Fatalf("paused case prematurely dispatched: %+v", later)
	}
	call("POST", "/evolution", `{"enabled":true,"requestId":"resume-evolution"}`, 200)
	second := awaitTrial(later.ID, "failed")
	if second.Evidence.BaseCommit != promoted || second.Evidence.CandidateCommit == promoted || !second.Evidence.Passed || second.ReviewedCommit != second.Evidence.CandidateCommit {
		t.Fatalf("second trial did not use the promoted revision: %+v", second)
	}
	s = current()
	if s.BaseCommit != promoted || s.BaseCaseID != first.ID || s.Failures < 1 || s.LatestReason != "trial_build_failed" || s.NextAttemptAt == nil {
		t.Fatalf("failed trial replaced the previous working version: %+v", s)
	}
	t.Logf("trial refused %s on %s, reason %s", second.Evidence.CandidateCommit, promoted, s.LatestReason)
	call("POST", "/evolution", `{"enabled":false,"requestId":"stop-evolution"}`, 200)
}
