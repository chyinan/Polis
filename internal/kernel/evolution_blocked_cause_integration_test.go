package kernel

import (
	"context"
	"os"
	"reflect"
	"sort"
	"testing"

	"polis/internal/core"
)

// TestBlockedEvolutionFailureKindsRunsOnMigratedSchema runs the real SQL of
// blockedEvolutionFailureKinds against the migrated schema. worker_observations
// has no created_at column, so a query that orders by it would fail and the
// caller would silently fall back to the plain summary.
func TestBlockedEvolutionFailureKindsRunsOnMigratedSchema(t *testing.T) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	ctx := context.Background()
	k, err := Open(ctx, dsn, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	scope, err := k.TXCreateCompany(ctx, "blocked-cause-co")
	if err != nil {
		t.Fatal(err)
	}
	if err = k.TXCreateMission(ctx, scope, "mission-1"); err != nil {
		t.Fatal(err)
	}
	if _, err = k.pool.Exec(ctx, `INSERT INTO tasks(company_id,id,mission_id,owner,kind,state) VALUES($1,$2,$3,$4,$5,'blocked')`, scope.company, "cause-task-1", "mission-1", "emp-backend", core.TaskKindCompat); err != nil {
		t.Fatal(err)
	}
	if _, err = k.pool.Exec(ctx, `INSERT INTO worker_sessions(company_id,id,employee_id,task_id,generation,epoch,incarnation,profile,state,stop_receipt) VALUES($1,$2,$3,$4,1,1,'inc-1','deterministic/fake','stopped','test-stop')`, scope.company, "cause-session-1", "emp-backend", "cause-task-1"); err != nil {
		t.Fatal(err)
	}
	observations := []struct{ id, data string }{
		{"cause-obs-1", `{"state":"failed","outcome":"transport_failure","usage":{"failure_kind":"timeout"}}`},
		{"cause-obs-2", `{"state":"inconclusive","outcome":"stopped","usage":{"failure_kind":"stop_reason","stop_reason":"max_tokens"}}`},
		{"cause-obs-3", `{"state":"failed","outcome":"cancelled","usage":{"failure_kind":"acp_error"}}`},
	}
	for _, o := range observations {
		if _, err = k.pool.Exec(ctx, `INSERT INTO worker_observations(company_id,id,session_id,reason,data) VALUES($1,$2,$3,'provider_terminal',$4)`, scope.company, o.id, "cause-session-1", []byte(o.data)); err != nil {
			t.Fatal(err)
		}
	}

	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	kinds, err := blockedEvolutionFailureKinds(ctx, tx, scope, "mission-1")
	if err != nil {
		t.Fatalf("blockedEvolutionFailureKinds on migrated schema: %v", err)
	}
	sort.Strings(kinds)
	want := []string{"stop_reason(max_tokens)", "timeout"}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	// The outer transaction must remain usable after the savepoint.
	var one int
	if err = tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
		t.Fatalf("outer transaction unusable: %d %v", one, err)
	}
}
