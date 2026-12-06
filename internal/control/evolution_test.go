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

func TestEvolutionSelectsEmployeeWithActualSupervisor(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLIS_OPENCODE_BINARY", binary)
	adapter := &RealProviderWorkerAdapter{runtime: provider.NewOpenCodeRuntime("test/employee", "default", 16)}
	s := NewService(nil, adapter)
	company := kernel.CompanyDetails{Roster: []organization.EmployeeDraft{
		{ID: "standalone", ModelProfile: "company-default"},
		{ID: "engineer", ManagerID: "manager", ModelProfile: "company-default"},
		{ID: "manager", Standby: true, ModelProfile: "company-default"},
	}}
	ctx := context.Background()
	id, err := s.repairEmployee(ctx, company, maintenance.Engine{}, "", true)
	if err != nil || id != "engineer" {
		t.Fatalf("managed employee %q: %v", id, err)
	}
	id, err = s.repairEmployee(ctx, company, maintenance.Engine{}, "", false)
	if err != nil || id != "standalone" {
		t.Fatalf("ordinary repair employee %q: %v", id, err)
	}
	company.Roster = company.Roster[:2]
	if _, err = s.repairEmployee(ctx, company, maintenance.Engine{}, "engineer", true); !errors.Is(err, core.Conflict) {
		t.Fatalf("missing manager accepted: %v", err)
	}
}

func TestEvolutionTrialRejectsStaleOrOperatorOnlyReview(t *testing.T) {
	s := new(Service)
	trial := kernel.EvolutionTrial{CaseID: "repair", Revision: 2, BaseCommit: "base", CandidateCommit: "candidate"}
	c := kernel.MaintenanceCase{ID: "repair", Revision: 2, IsEvolution: true, Status: "approved", TrialStatus: "testing", Evidence: kernel.MaintenanceCandidateEvidence{BaseCommit: "base", CandidateCommit: "candidate", Passed: true}}
	if reason := s.checkEvolutionCandidate(context.Background(), c, trial); reason != "evidence_mismatch" {
		t.Fatalf("no manager: %s", reason)
	}
	c.ReviewedCommit = trial.CandidateCommit
	c.Revision++
	if reason := s.checkEvolutionCandidate(context.Background(), c, trial); reason != "evidence_mismatch" {
		t.Fatalf("stale revision: %s", reason)
	}
	c.Revision = trial.Revision
	c.TrialStatus = ""
	if reason := s.checkEvolutionCandidate(context.Background(), c, trial); reason != "evidence_mismatch" {
		t.Fatalf("cleared trial: %s", reason)
	}
}
