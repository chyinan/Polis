package kernel

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/organization"
	"polis/internal/taskvalidation"
)

// Each integration fixture owns a distinct company inside the disposable DSN.
// Archiving only its own row makes the singleton available to the next fixture,
// including tests that explicitly restart the kernel and release its original pool.
func provisionTestSelfEvolutionCompany(t *testing.T, k *Kernel) Scope {
	t.Helper()
	id := "self-evolution-" + newID()
	draft := organization.CompanyDraft{ID: id, Name: id, WorkspaceRoot: t.TempDir(), Roster: organization.DefaultRoster()}
	scope, err := k.ProvisionSelfEvolutionCompany(context.Background(), draft, "create-owner")
	must(t, err)
	t.Cleanup(func() {
		ctx := context.Background()
		conn, err := pgx.Connect(ctx, os.Getenv("POLIS_TEST_DSN"))
		must(t, err)
		defer conn.Close(ctx)
		_, err = conn.Exec(ctx, "UPDATE companies SET state='archived' WHERE id=$1 AND self_evolution", id)
		must(t, err)
	})
	return scope
}

func TestSelfEvolutionCompanyMandateAndLegacyFences(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	must(t, err)
	defer k.Close()
	regular, err := k.TXCreateCompany(ctx, "ordinary-"+newID())
	must(t, err)
	ordinary, err := k.CompanyDetails(ctx, regular.company)
	must(t, err)
	if ordinary.SelfEvolution || ordinary.Mandate != "" {
		t.Fatalf("ordinary charter %+v", ordinary)
	}
	draft := organization.CompanyDraft{ID: regular.company, Name: "New owner " + newID(), WorkspaceRoot: t.TempDir(), Roster: organization.DefaultRoster()}
	if _, err = k.ProvisionSelfEvolutionCompany(ctx, draft, "same-id"); !errors.Is(err, core.Conflict) {
		t.Fatalf("adopted existing id: %v", err)
	}
	draft.ID = "owner-" + newID()
	draft.Name = regular.company
	if _, err = k.ProvisionSelfEvolutionCompany(ctx, draft, "same-name"); !errors.Is(err, core.Conflict) {
		t.Fatalf("adopted existing name: %v", err)
	}
	draft.Name = "Owner " + newID()
	// Two distinct provisioning commands must not create two owners.
	type creation struct {
		draft organization.CompanyDraft
		err   error
	}
	results := make(chan creation, 2)
	for _, id := range []string{draft.ID, "owner-" + newID()} {
		proposal := draft
		proposal.ID = id
		go func() {
			_, err := k.ProvisionSelfEvolutionCompany(ctx, proposal, "create-mandate")
			results <- creation{proposal, err}
		}()
	}
	successes := 0
	for range 2 {
		result := <-results
		if result.err == nil {
			successes++
			draft = result.draft
		} else if !errors.Is(result.err, core.Conflict) {
			t.Fatal(result.err)
		}
	}
	if successes != 1 {
		t.Fatalf("provisioned %d owners", successes)
	}
	defer func() { _, err = k.TXArchiveCompany(ctx, draft.ID, "cleanup-mandate"); must(t, err) }()
	_, err = k.ProvisionSelfEvolutionCompany(ctx, draft, "create-mandate")
	must(t, err)
	owner, err := k.GetSelfEvolutionCompanyID(ctx)
	must(t, err)
	company, err := k.CompanyDetails(ctx, owner)
	must(t, err)
	if owner != draft.ID || !company.SelfEvolution || company.Mandate != SelfEvolutionMandate || len(company.Roster) != len(draft.Roster) {
		t.Fatalf("wrong owner: %+v", company)
	}
	if active, err := k.ActiveMissionID(ctx, owner); err != nil || active != "" {
		t.Fatalf("mandate occupied a mission slot: %s %v", active, err)
	}
	if _, err = k.CreateMaintenanceCase(ctx, regular.company, "Try", "ordinary scope", "wrong-company"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary creation: %v", err)
	}

	contract := &taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{"done"}}
	old, err := k.TXCreateMissionGoalWithAcceptance(ctx, regular, "Pre-upgrade mission", "Keep the old state", contract, "old-mission")
	must(t, err)
	_, err = k.TXStartMissionCommand(ctx, regular, old.ID, "start-old")
	must(t, err)
	b, p := startMaintenanceTestWorker(t, k, regular, old.ID)
	_, err = k.TXRecordProviderTerminal(ctx, b, "failed", "transport_failure", nil, "ordinary-failure")
	must(t, err)
	var n int
	must(t, k.pool.QueryRow(ctx, "SELECT count(*) FROM maintenance_cases WHERE company_id=ANY($1::text[])", []string{regular.company, owner}).Scan(&n))
	if n != 0 {
		t.Fatal("ordinary provider failures reached a repair queue")
	}
	if _, err = k.GetMaintenanceCaseForMission(ctx, regular.company, old.ID); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("ordinary mission dispatch: %v", err)
	}
	caseID := newID()
	_, err = k.pool.Exec(ctx, `INSERT INTO maintenance_cases(company_id,id,title,description,category,mission_id,employee_id,base_commit)
VALUES($1,$2,'Historical repair','Stored before upgrade','request',$3,$4,$5)`, regular.company, caseID, old.ID, b.employee, strings.Repeat("a", 40))
	must(t, err)
	_, err = k.pool.Exec(ctx, "UPDATE companies SET maintenance_automation_enabled=true WHERE id=$1", regular.company)
	must(t, err)
	if _, err = k.GetMaintenanceCaseForMission(ctx, regular.company, old.ID); !errors.Is(err, core.Denied) {
		t.Fatalf("obsolete repair reached ordinary dispatch: %v", err)
	}
	if _, err = k.ClaimMaintenanceCaseForWorker(ctx, b, caseID, "old-worker"); err == nil {
		t.Fatal("historical worker claimed repository access")
	}
	if _, err = k.CreateMaintenanceCase(ctx, regular.company, "Old repair", "Read existing command receipt", "wrong-company"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("historical command: %v", err)
	}
	if claim, err := k.ClaimAutomaticMaintenance(ctx, regular.company); err != nil || claim != nil {
		t.Fatalf("ordinary automation claim: %+v %v", claim, err)
	}
	companies, err := k.ListMaintenanceAutomationCompanies(ctx)
	must(t, err)
	for _, id := range companies {
		if id == regular.company {
			t.Fatal("legacy auto-dispatch opt-in selected")
		}
	}
	stopProductDeliveryWorker(t, k, b, p)
	_, err = k.TXCancelMission(ctx, regular, old.ID, "stop-legacy")
	must(t, err)
	must(t, k.pool.QueryRow(ctx, "SELECT count(*) FROM maintenance_cases WHERE company_id=$1 AND id=$2", regular.company, caseID).Scan(&n))
	if n != 1 {
		t.Fatal("legacy history missing")
	}
	_, err = k.TXArchiveCompany(ctx, owner, "archive-owner")
	must(t, err)
	id, err := k.GetSelfEvolutionCompanyID(ctx)
	must(t, err)
	if id != "" {
		t.Fatal("archived owner still active")
	}
	if _, err = k.CreateMaintenanceCase(ctx, owner, "New", "Archived scope", "after-archive"); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("archived authority: %v", err)
	}
	draft.ID = "successor-" + newID()
	_, err = k.ProvisionSelfEvolutionCompany(ctx, draft, "create-successor")
	must(t, err)
}
