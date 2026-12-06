package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/organization"
)

func TestMaintenanceDispatchRecordsOnlySafeFailureCodes(t *testing.T) {
	for _, test := range []struct {
		err           error
		state, reason string
	}{
		{core.ConflictError{CurrentState: "occupied", Reason: "private diagnostic"}, "deferred", "occupied"},
		{core.ConflictError{CurrentState: "worker_unavailable", Reason: "private diagnostic"}, "failed", "provider_unavailable"},
		{context.DeadlineExceeded, "failed", "dispatch_timeout"},
		{errors.New("private provider output"), "failed", "dispatch_failed"},
	} {
		state, reason := automaticDispatchFailure(test.err)
		if state != test.state || reason != test.reason {
			t.Fatalf("recorded %s %s, want %s %s", state, reason, test.state, test.reason)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	new(Service).RunMaintenanceDispatcher(ctx) // A stopped server must not poll.
}

func TestAutomaticMaintenancePreflightFailureConsumesSingleAttempt(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := kernel.Open(ctx, dsn, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	companyID := fmt.Sprintf("maint-dispatch-%d", time.Now().UnixNano())
	service := NewService(k, nil) // Preflight fails before any provider can be invoked.
	draft := organization.CompanyDraft{ID: companyID, Name: companyID, WorkspaceRoot: t.TempDir(), Roster: organization.DefaultRoster()}
	if _, err = service.CreateCompany(ctx, CreateCompanyRequest{CompanyDraft: draft, SelfEvolution: true, RequestID: "dedicated-maintainer"}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := k.TXArchiveCompany(ctx, companyID, "archive-test"); err != nil {
			t.Error(err)
		}
	}()
	repair, err := k.CreateMaintenanceCase(ctx, companyID, "Repair the harness", "Reproduce the failing job.", "operator-need")
	if err != nil {
		t.Fatal(err)
	}
	if err = service.dispatchCompanyMaintenance(ctx, companyID); err != nil {
		t.Fatal(err)
	}
	if policy, err := k.GetMaintenanceAutomation(ctx, companyID); err != nil || policy.Enabled || policy.LatestState != "" {
		t.Fatalf("default policy: %+v %v", policy, err)
	}
	if _, err = service.SetMaintenanceAutoDispatch(ctx, companyID, true, "enable"); err != nil {
		t.Fatal(err)
	}
	if err = service.dispatchCompanyMaintenance(ctx, companyID); err != nil {
		t.Fatal(err)
	}
	policy, err := k.GetMaintenanceAutomation(ctx, companyID)
	if err != nil {
		t.Fatal(err)
	}
	if policy.LatestCaseID != repair.ID || policy.LatestState != "failed" || policy.LatestMessage != "provider_unavailable" {
		t.Fatalf("unexpected failure record: %+v", policy)
	}
	other, err := k.CreateMaintenanceCase(ctx, companyID, "Another repair", "Waits until the next UTC day.", "next-need")
	if err != nil {
		t.Fatal(err)
	}
	if err = service.dispatchCompanyMaintenance(ctx, companyID); err != nil {
		t.Fatal(err)
	}
	other, err = k.GetMaintenanceCase(ctx, companyID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if other.AutoAttemptStatus != "" || other.MissionID != "" {
		t.Fatalf("daily limit bypassed: %+v", other)
	}
}
