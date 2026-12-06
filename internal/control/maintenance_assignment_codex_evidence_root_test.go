package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"polis/internal/codex"
	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/maintenance"
	"polis/internal/organization"
	"polis/internal/provider"
)

func TestMaintenanceAssignmentSkipsManagerWithFileEvidenceRoot(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLIS_OPENCODE_BINARY", binary)

	root := t.TempDir()
	authFile := filepath.Join(root, "auth.json")
	if err := os.WriteFile(authFile, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	evidenceFile := filepath.Join(root, "evidence-file")
	if err := os.WriteFile(evidenceFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	adapter := &RealProviderWorkerAdapter{
		runtime: provider.NewOpenCodeRuntime("test/employee", "default", 16),
		localCodex: &provider.CodexRuntimeConfig{
			Binary:          binary,
			AuthFile:        authFile,
			Root:            root,
			EvidenceRoot:    evidenceFile,
			TransportPolicy: codex.DefaultTransportPolicy(),
		},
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

	id, err := service.repairEmployee(ctx, company, engine, "", true)
	if id != "engineer-b" || err != nil {
		t.Fatalf("unpinned repair: got employee %q, error %v; want engineer-b and no error", id, err)
	}

	id, err = service.repairEmployee(ctx, company, engine, "emp-backend", true)
	var conflict core.ConflictError
	if id != "" || !errors.As(err, &conflict) || conflict.CurrentState != "manager_unavailable" {
		t.Fatalf("pinned repair: got employee %q, error %v; want empty employee and manager_unavailable", id, err)
	}

	for _, evidenceRoot := range []string{root, filepath.Join(root, "missing-evidence")} {
		adapter.localCodex.EvidenceRoot = evidenceRoot
		id, err := service.repairEmployee(ctx, company, engine, "", true)
		if id != "emp-backend" || err != nil {
			t.Fatalf("Codex evidence root %q: got employee %q, error %v; want emp-backend and no error", evidenceRoot, id, err)
		}
	}
}
