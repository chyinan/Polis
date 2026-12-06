package control

import (
	"context"
	"errors"
	"os"
	"testing"

	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/maintenance"
	"polis/internal/organization"
	"polis/internal/provider"
)

func TestUnpinnedRepairSelectsEmployeeWithReadySupervisor(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLIS_OPENCODE_BINARY", binary)

	adapter := &RealProviderWorkerAdapter{
		runtime:    provider.NewOpenCodeRuntime("test/employee", "default", 16),
		localCodex: &provider.CodexRuntimeConfig{},
	}
	service := NewService(nil, adapter)
	company := kernel.CompanyDetails{Roster: []organization.EmployeeDraft{
		{ID: "emp-backend", DisplayName: "Backend", ManagerID: "emp-planning", ModelProfile: "company-default"},
		{ID: "engineer-b", DisplayName: "Engineer B", ManagerID: "manager-b", ModelProfile: "company-default"},
		{ID: "emp-planning", DisplayName: "Planning", Standby: true, ModelProfile: "codex:review-model#high"},
		{ID: "manager-b", DisplayName: "Manager B", Standby: true, ModelProfile: "company-default"},
	}}
	ctx := context.Background()
	engine := maintenance.Engine{}

	id, err := service.repairEmployee(ctx, company, engine, "", false)
	if id != "engineer-b" || err != nil {
		t.Fatalf("unpinned repair: got employee %q, error %v; want engineer-b and no error", id, err)
	}

	id, err = service.repairEmployee(ctx, company, engine, "emp-backend", false)
	var conflict core.ConflictError
	if id != "" || !errors.As(err, &conflict) || conflict.CurrentState != "manager_unavailable" {
		t.Fatalf("pinned repair: got employee %q, error %v; want empty employee and manager_unavailable", id, err)
	}

	company.Roster[2].ModelProfile = "company-default"
	id, err = service.repairEmployee(ctx, company, engine, "", false)
	if id != "emp-backend" || err != nil {
		t.Fatalf("both supervisors ready: got employee %q, error %v; want emp-backend and no error", id, err)
	}
}
