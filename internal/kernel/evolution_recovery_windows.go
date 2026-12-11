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

// SweepAbandonedStops finalizes sessions of this incarnation that are left in
// 'stopping' after the owning worker's stop confirmation failed. owned reports
// sessions whose cleanup is still in progress; those are never touched. Only an
// exited provider process counts as proof (an inaccessible PID does not).
func (k *Kernel) SweepAbandonedStops(ctx context.Context, owned func(session string) bool) (int, error) {
	rows, err := k.pool.Query(ctx, `SELECT company_id,id,employee_id,task_id,process_pid FROM worker_sessions
 WHERE state='stopping' AND incarnation=$1 AND process_pid BETWEEN 1 AND 4294967295`, k.incarnation)
	if err != nil {
		return 0, err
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
		return 0, err
	}
	swept := 0
	for _, s := range items {
		if owned(s.id) || !desktopProcessGone(s.pid) {
			continue
		}
		ok, err := k.sweepStop(ctx, s.company, s.id, s.employee, s.task, s.pid)
		if err != nil {
			return swept, err
		}
		if ok {
			swept++
		}
	}
	return swept, nil
}

func (k *Kernel) sweepStop(ctx context.Context, company, id, employee, task string, pid uint32) (bool, error) {
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, "UPDATE worker_sessions SET state='stopped',stop_receipt='stop sweep: absent process after unconfirmed cleanup' WHERE company_id=$1 AND id=$2 AND state='stopping' AND process_pid=$3", company, id, int64(pid))
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE tasks t SET state='ready',
 flow_note=CASE WHEN t.flow_note LIKE '%Resume saved changes.%' THEN t.flow_note ELSE t.flow_note || ' Resume saved changes. Inspect repository_diff and rerun repository_verify before editing.' END
 WHERE t.company_id=$1 AND t.id=$2 AND t.state='working'
 AND NOT EXISTS (SELECT 1 FROM worker_sessions s WHERE s.company_id=t.company_id AND s.task_id=t.id AND s.state<>'stopped')`, company, task); err != nil {
		return false, err
	}
	if err = appendEvent(ctx, tx, Scope{company}, "worker.recovered", Receipt{ID: id, Employee: employee, Status: "stopped"}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
