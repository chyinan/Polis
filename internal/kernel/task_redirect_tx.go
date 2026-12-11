// pattern: Imperative Shell
package kernel

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

// redirectTask runs inside TXWrite. Any error rolls the whole transaction
// back, so a rejected redirect never leaves a changed note, state or message.
// It only acts on an assigned child of the caller's current working task.
func (k *Kernel) redirectTask(ctx context.Context, tx pgx.Tx, b Binding, childID, goal string, cancel bool, inbox *peerInboxAddress) (Receipt, error) {
	s := b.scope
	currentID, err := k.requireProductTaskWorking(ctx, tx, b)
	if err != nil {
		return Receipt{}, err
	}
	parent, err := taskRow(ctx, tx, s, currentID)
	if err != nil {
		return Receipt{}, err
	}
	if parent.Kind != core.TaskKindCompat || !delegatingPhase(parent.FlowPhase) {
		return Receipt{}, core.Denied
	}
	var owner, phase, flowParent, state, note string
	err = tx.QueryRow(ctx, "SELECT owner,flow_phase,COALESCE(flow_parent,''),state,flow_note FROM tasks WHERE company_id=$1 AND id=$2 AND mission_id=$3 FOR UPDATE", s.company, childID, parent.Mission).Scan(&owner, &phase, &flowParent, &state, &note)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, core.OutOfScope
	}
	if err != nil {
		return Receipt{}, err
	}
	action, err := resolveDelegationRedirect(parent.Owner, b.employee, phase, flowParent, parent.ID, state, goal, cancel)
	if err != nil {
		return Receipt{}, err
	}
	status, message := "redirected", "委派目标已更新："+goal
	if action == redirectCancel {
		if _, err = tx.Exec(ctx, "UPDATE tasks SET state='cancelled' WHERE company_id=$1 AND id=$2", s.company, childID); err != nil {
			return Receipt{}, err
		}
		status, message = "cancelled", "委派已撤回"
	} else {
		// The change is folded straight into the child's goal, the same way an
		// acknowledged requirement change is, so work_current, review and
		// recovery all see it. The notification below is informational only.
		if next := requirementChangeNote(note, b.employee, goal); next != note {
			if _, err = tx.Exec(ctx, "UPDATE tasks SET flow_note=$3 WHERE company_id=$1 AND id=$2", s.company, childID, next); err != nil {
				return Receipt{}, err
			}
		}
	}
	if err = handoffMessage(ctx, tx, s, parent.Mission, childID, b.employee, owner, message); err != nil {
		return Receipt{}, err
	}
	*inbox = peerInboxAddress{s.company, childID}
	return Receipt{ID: childID, Employee: b.employee, Status: status}, nil
}
