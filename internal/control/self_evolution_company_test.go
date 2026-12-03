package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/organization"
	"polis/internal/provider"
)

func TestDedicatedCompanyOwnsRepairMissions(t *testing.T) {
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
	worker := new(recordingWorkerAdapter)
	service := NewService(k, worker)
	groupID := fmt.Sprintf("mandate-%d", time.Now().UnixNano())
	ordinary := organization.CompanyDraft{ID: groupID + "-biz", Name: groupID + " Business", WorkspaceRoot: t.TempDir(), Roster: organization.DefaultRoster()}
	if _, err := service.CreateCompany(ctx, CreateCompanyRequest{CompanyDraft: ordinary, RequestID: "company"}); err != nil {
		t.Fatal(err)
	}
	business, err := service.GetCompany(ctx, ordinary.ID)
	if err != nil || business.SelfEvolution || business.Mandate != "" {
		t.Fatalf("ordinary company: %+v, %v", business, err)
	}
	if _, err := service.ListMaintenance(ctx, ordinary.ID); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary maintenance queue: %v", err)
	}
	if _, err := service.CreateMaintenance(ctx, ordinary.ID, "request", "ordinary request", "create-repair"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary maintenance request: %v", err)
	}
	if _, err := service.SetMaintenanceAutoDispatch(ctx, ordinary.ID, true, "enable"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary automation: %v", err)
	}
	if _, err := service.SetEvolution(ctx, ordinary.ID, true, "enable-evolution"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary self-evolution: %v", err)
	}
	mission, err := service.CreateMission(ctx, ordinary.ID, CreateMissionRequest{Title: "Customer delivery", Goal: "Prepare the delivery", RequestID: "ordinary-mission"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.StartMission(ctx, ordinary.ID, MissionCommandRequest{MissionID: mission.TargetID, RequestID: "start"}); err != nil {
		t.Fatal(err)
	}
	if _, err = service.CancelMission(ctx, ordinary.ID, MissionCommandRequest{MissionID: mission.TargetID, RequestID: "cancel"}); err != nil {
		t.Fatal(err)
	}
	owner := organization.CompanyDraft{ID: groupID + "-maint", Name: groupID + " Maintainer", WorkspaceRoot: t.TempDir(), Roster: organization.DefaultRoster()}
	provision := CreateCompanyRequest{CompanyDraft: owner, RequestID: "provision", SelfEvolution: true}
	for range 2 {
		if _, err = service.CreateCompany(ctx, provision); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { _, _ = k.TXArchiveCompany(ctx, owner.ID, "cleanup") }()
	company, err := service.GetCompany(ctx, owner.ID)
	if err != nil || !company.SelfEvolution || company.Mandate == "" {
		t.Fatalf("dedicated company: %+v %v", company, err)
	}
	if _, err := service.SetEvolution(ctx, owner.ID, true, "enable-evolution"); !errors.Is(err, core.Conflict) {
		t.Fatalf("enabled self-evolution with unavailable runtime: %v", err)
	}
	if state, err := service.SetEvolution(ctx, owner.ID, false, "pause-evolution"); err != nil || state.Enabled || state.BaseCommit != "" {
		t.Fatalf("offline pause: %+v %v", state, err)
	}
	repair, err := service.CreateMaintenance(ctx, owner.ID, "Repair a failure", "Reproduce it in isolation.", "create")
	if err != nil {
		t.Fatal(err)
	}
	repair, err = k.PrepareMaintenanceMission(ctx, owner.ID, repair.ID, core.EmployeeBackendID, strings.Repeat("a", 40), "bind")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.GetMaintenance(ctx, ordinary.ID, repair.ID); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary read of owner case: %v", err)
	}
	if _, err = k.TXArchiveCompany(ctx, owner.ID, "retire"); err != nil {
		t.Fatal(err)
	}
	retiredScope := k.LocalScope(owner.ID)
	if _, err = k.TXStartMission(ctx, retiredScope, repair.MissionID, "retired-cli-start"); !errors.Is(err, core.Denied) {
		t.Fatalf("legacy activation accepted retired repair: %v", err)
	}
	if _, err = k.StartMissionWithWorkers(ctx, retiredScope, repair.MissionID, "retired-start", false); !errors.Is(err, core.Denied) {
		t.Fatalf("kernel activation accepted retired repair: %v", err)
	}
	if _, err = k.PrepareAssignedProductTask(ctx, retiredScope, repair.MissionID, "Repair a failure", "retired-assignment", core.EmployeeBackendID); !errors.Is(err, core.Denied) {
		t.Fatalf("task preparation accepted retired repair: %v", err)
	}
	if _, err = service.StartMission(ctx, owner.ID, MissionCommandRequest{MissionID: repair.MissionID, RequestID: "restart-history"}); !errors.Is(err, core.Denied) {
		t.Fatalf("ordinary start accepted historical repair: %v", err)
	}
	if len(worker.started) != 1 {
		t.Fatalf("workers started %v", worker.started)
	}
	providerAdapter, err := NewRealProviderWorkerAdapter(k, provider.NewFakeRuntime(provider.FakeRuntimeConfig{}))
	if err != nil {
		t.Fatal(err)
	}
	if err = providerAdapter.Start(ctx, owner.ID, repair.MissionID); !errors.Is(err, core.Denied) {
		t.Fatalf("direct worker dispatch accepted historical repair: %v", err)
	}
}
