//go:build windows

package kernel

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"polis/internal/core"
)

// TestSweepAbandonedStopsFinalizesOnlyOrphanedExitedSessions covers the case
// where cleanup failed after TXBeginStop: the session stays 'stopping' with an
// exited provider process and no owning worker. Only that session may be
// finalized; owned, still-running and foreign-incarnation sessions are left alone.
func TestSweepAbandonedStopsFinalizesOnlyOrphanedExitedSessions(t *testing.T) {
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
	scope, err := k.TXCreateCompany(ctx, "stop-sweep-co")
	if err != nil {
		t.Fatal(err)
	}
	if err = k.TXCreateMission(ctx, scope, "mission-1"); err != nil {
		t.Fatal(err)
	}

	// A real process that has already exited gives a genuine "gone" PID.
	exited := exec.Command("cmd.exe", "/c", "exit 0")
	if err = exited.Run(); err != nil {
		t.Fatal(err)
	}
	gonePID := exited.ProcessState.Pid()
	if !desktopProcessGone(uint32(gonePID)) {
		t.Skipf("pid %d was reused before the sweep could observe it", gonePID)
	}
	livePID := os.Getpid()

	// employee_work_slot allows one working task per owner, so each case uses its own employee.
	cases := []struct {
		session, task, employee, incarnation string
		pid                                  int
	}{
		{"sweep-orphan", "sweep-task-orphan", "emp-backend", k.incarnation, gonePID},
		{"sweep-owned", "sweep-task-owned", "emp-frontend", k.incarnation, gonePID},
		{"sweep-live", "sweep-task-live", "emp-review", k.incarnation, livePID},
		{"sweep-foreign", "sweep-task-foreign", "emp-planning", "other-incarnation", gonePID},
	}
	for _, c := range cases {
		if _, err = k.pool.Exec(ctx, `INSERT INTO tasks(company_id,id,mission_id,owner,kind,state,flow_phase,flow_note) VALUES($1,$2,'mission-1',$3,$4,'working','assigned','progress')`, scope.company, c.task, c.employee, core.TaskKindCompat); err != nil {
			t.Fatal(err)
		}
		if _, err = k.pool.Exec(ctx, `INSERT INTO worker_sessions(company_id,id,employee_id,task_id,generation,epoch,incarnation,profile,state,process_pid) VALUES($1,$2,$3,$4,1,1,$5,'deterministic/fake','stopping',$6)`, scope.company, c.session, c.employee, c.task, c.incarnation, c.pid); err != nil {
			t.Fatal(err)
		}
	}

	owned := func(id string) bool { return id == "sweep-owned" }
	n, err := k.SweepAbandonedStops(ctx, owned)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("swept %d sessions, want 1", n)
	}

	sessionState := func(id string) (state, receipt string) {
		t.Helper()
		var r *string
		if err := k.pool.QueryRow(ctx, `SELECT state,stop_receipt FROM worker_sessions WHERE company_id=$1 AND id=$2`, scope.company, id).Scan(&state, &r); err != nil {
			t.Fatal(err)
		}
		if r != nil {
			receipt = *r
		}
		return
	}
	taskState := func(id string) (state, note string) {
		t.Helper()
		if err := k.pool.QueryRow(ctx, `SELECT state,flow_note FROM tasks WHERE company_id=$1 AND id=$2`, scope.company, id).Scan(&state, &note); err != nil {
			t.Fatal(err)
		}
		return
	}

	if s, r := sessionState("sweep-orphan"); s != "stopped" || !strings.HasPrefix(r, "stop sweep:") {
		t.Fatalf("orphan session = %q %q, want stopped with sweep receipt", s, r)
	}
	if s, note := taskState("sweep-task-orphan"); s != "ready" || strings.Count(note, "Resume saved changes.") != 1 {
		t.Fatalf("orphan task = %q %q, want ready with one resume note", s, note)
	}
	for _, c := range cases[1:] {
		if s, _ := sessionState(c.session); s != "stopping" {
			t.Fatalf("%s session = %q, want untouched stopping", c.session, s)
		}
		if s, _ := taskState(c.task); s != "working" {
			t.Fatalf("%s task = %q, want untouched working", c.task, s)
		}
	}
	var recovered int
	if err = k.pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE company_id=$1 AND kind='worker.recovered' AND payload->>'id'='sweep-orphan'`, scope.company).Scan(&recovered); err != nil {
		t.Fatal(err)
	}
	if recovered != 1 {
		t.Fatalf("worker.recovered events = %d, want 1", recovered)
	}

	// A second sweep is a no-op: nothing is double-finalized.
	if n, err = k.SweepAbandonedStops(ctx, owned); err != nil || n != 0 {
		t.Fatalf("second sweep = %d %v, want 0 nil", n, err)
	}
}
