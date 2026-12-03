package kernel

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/windows"
)

// An inaccessible or reused PID is not proof of termination.
func desktopProcessGone(pid uint32) bool {
	if pid == 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err == nil {
		defer windows.CloseHandle(h)
		result, waitErr := windows.WaitForSingleObject(h, 0)
		return waitErr == nil && result == windows.WAIT_OBJECT_0
	}
	return pid > 0 && errors.Is(err, windows.ERROR_INVALID_PARAMETER)
}

func (k *Kernel) recoverDesktopEvolution(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT s.company_id,s.id,s.employee_id,s.task_id,s.process_pid
 FROM worker_sessions s JOIN companies co ON co.id=s.company_id AND co.self_evolution AND co.state='active'
 JOIN tasks t ON t.company_id=s.company_id AND t.id=s.task_id
 JOIN maintenance_cases c ON c.company_id=t.company_id AND c.mission_id=t.mission_id AND c.is_evolution
 WHERE s.state='reconcile_required' AND s.incarnation<>$1 AND s.process_pid BETWEEN 1 AND 4294967295
 AND t.flow_phase IN ('assigned','plan','review','impact','acceptance')`, k.incarnation)
	if err != nil {
		return err
	}
	type session struct {
		company, id, employee, task string
		pid                         uint32
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (session, error) {
		var s session
		err := r.Scan(&s.company, &s.id, &s.employee, &s.task, &s.pid)
		return s, err
	})
	if err != nil {
		return err
	}
	for _, s := range items {
		if !desktopProcessGone(s.pid) {
			continue
		}
		if _, err = tx.Exec(ctx, "UPDATE worker_sessions SET state='stopped',stop_receipt='desktop recovery: fenced controller and absent process' WHERE company_id=$1 AND id=$2", s.company, s.id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE tasks SET flow_note=flow_note || ' Resume saved changes. Inspect repository_diff and rerun repository_verify before editing.'
 WHERE company_id=$1 AND id=$2 AND state='working' AND flow_phase='assigned' AND flow_note NOT LIKE '%Resume saved changes.%'`, s.company, s.task); err != nil {
			return err
		}
		if err = appendEvent(ctx, tx, Scope{s.company}, "worker.recovered", Receipt{ID: s.id, Employee: s.employee, Status: "stopped"}); err != nil {
			return err
		}
	}
	return nil
}
