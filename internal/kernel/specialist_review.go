package kernel

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

func specialist(phase string) bool { return phase == "impact" || phase == "acceptance" }

func handoffMessage(ctx context.Context, tx pgx.Tx, s Scope, mission, task, sender, recipient, body string) error {
	id := newID()
	_, err := tx.Exec(ctx, `INSERT INTO messages(company_id,id,mission_id,task_id,sender,recipient,kind,body) VALUES($1,$2,$3,$4,$5,$6,'fyi',$7)`, s.company, id, mission, task, sender, recipient, body)
	if err != nil {
		return err
	}
	return appendEvent(ctx, tx, s, "mission.peer.sent", Receipt{ID: id, Employee: sender, Status: "persisted"})
}
func (k *Kernel) assignSpecialists(ctx context.Context, tx pgx.Tx, s Scope, t Task, manager, note string) error {
	jobs := []struct{ role, phase, goal, owner string }{
		{"frontend", "impact", "Assess user-visible behavior, frontend/API compatibility, and edge cases. Explain the evidence even if there is no UI impact.", ""},
		{"review", "acceptance", "Independently assess correctness, regression coverage and acceptance criteria.", ""},
	}
	for i := range jobs {
		job := &jobs[i]
		err := tx.QueryRow(ctx, `SELECT id FROM employees WHERE company_id=$1 AND enabled AND NOT standby AND role_name=$2 AND id NOT IN ($3,$4)
 ORDER BY (manager_id=$4) DESC NULLS LAST,id LIMIT 1`, s.company, job.role, t.Owner, manager).Scan(&job.owner)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
	}
	for i, job := range jobs {
		if job.owner == "" {
			continue
		}
		handoff := job.goal
		if peer := jobs[1-i].owner; peer != "" {
			handoff += "\nYour fellow specialist's employee ID is " + peer + ". Send your concrete findings or questions in Chinese to that employee with peer_send. Check for their reply with peer_receive at most twice. Address any reply in your verdict and submit even if no reply arrives."
		}
		if err := k.insertHandoff(ctx, tx, s, t, job.owner, job.phase, handoff+"\n"+note, supervisorContract()); err != nil {
			return err
		}
	}
	return nil
}

func (k *Kernel) submitSpecialist(ctx context.Context, tx pgx.Tx, s Scope, t, parent Task, manager, decision, note string) error {
	var review string
	err := tx.QueryRow(ctx, `UPDATE tasks SET flow_note=$5||chr(10)||flow_note WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND owner=$4 AND flow_phase='review' AND state='ready' RETURNING id`, s.company, parent.ID, parent.Generation, manager, t.Owner+" · "+decision+" · "+note).Scan(&review)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE tasks SET state='completed',plan=jsonb_build_object('decision',$3::text) WHERE company_id=$1 AND id=$2`, s.company, t.ID, decision)
	if err != nil {
		return err
	}
	return handoffMessage(ctx, tx, s, t.Mission, review, t.Owner, manager, note)
}
