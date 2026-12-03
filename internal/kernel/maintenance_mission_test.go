package kernel

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"polis/internal/core"
)

func TestMaintenanceMissionPreparationIsAtomic(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	must(t, err)
	defer k.Close()
	scope := provisionTestSelfEvolutionCompany(t, k)
	repair, err := k.CreateMaintenanceCase(ctx, scope.company, "Repair harness", "Reproduce the timeout", "request")
	must(t, err)
	base := strings.Repeat("b", 40)
	_, err = k.PrepareMaintenanceMission(ctx, scope.company, repair.ID, "absent-employee", base, "prepare-invalid")
	if !errors.Is(err, core.Conflict) {
		t.Fatalf("ineligible owner: %v", err)
	}
	countMissions := func() int {
		t.Helper()
		var n int
		must(t, k.pool.QueryRow(ctx, "SELECT count(*) FROM missions WHERE company_id=$1", scope.company).Scan(&n))
		return n
	}
	if n := countMissions(); n != 0 {
		t.Fatalf("failed binding published %d draft(s)", n)
	}
	type outcome struct {
		repair MaintenanceCase
		err    error
	}
	results := make(chan outcome, 2)
	for _, key := range []string{"prepare-first", "prepare-second"} {
		go func(key string) {
			value, err := k.PrepareMaintenanceMission(ctx, scope.company, repair.ID, core.EmployeeBackendID, base, key)
			results <- outcome{value, err}
		}(key)
	}
	first, second := <-results, <-results
	must(t, first.err)
	must(t, second.err)
	if first.repair.MissionID == "" || first.repair.MissionID != second.repair.MissionID || first.repair.MissionState != "draft" || first.repair.Evidence.BaseCommit != base || first.repair.EmployeeID != core.EmployeeBackendID || countMissions() != 1 {
		t.Fatalf("concurrent preparation: %+v / %+v", first, second)
	}
}
