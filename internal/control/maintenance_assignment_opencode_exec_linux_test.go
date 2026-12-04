package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/maintenance"
	"polis/internal/organization"
	"polis/internal/provider"
)

func TestMaintenanceAssignmentRejectsNonExecutableOpenCodeBinary(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(binary, program, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLIS_OPENCODE_BINARY", binary)

	adapter := &RealProviderWorkerAdapter{
		runtime: provider.NewOpenCodeRuntime("test/employee", "default", 16),
	}
	service := NewService(nil, adapter)
	company := kernel.CompanyDetails{Roster: []organization.EmployeeDraft{
		{ID: "emp-backend", DisplayName: "Backend", ModelProfile: "company-default"},
	}}
	ctx := context.Background()
	engine := maintenance.Engine{}

	id, err := service.repairEmployee(ctx, company, engine, "emp-backend", false)
	if id != "emp-backend" || err != nil {
		t.Fatalf("mode 0700: got employee %q, error %v; want emp-backend and no error", id, err)
	}

	if err := os.Chmod(binary, 0600); err != nil {
		t.Fatal(err)
	}
	id, err = service.repairEmployee(ctx, company, engine, "emp-backend", false)
	var conflict core.ConflictError
	if id != "" || !errors.As(err, &conflict) || conflict.CurrentState != "worker_unavailable" {
		t.Fatalf("mode 0600: got employee %q, error %v; want empty employee and worker_unavailable", id, err)
	}
}
