// pattern: Functional Core + transactional Imperative Shell helper
// Delegation failure follow-up: when a delegated child task stops being able to
// finish (blocked or cancelled), the delegating employee is told in its own
// peer inbox instead of waiting forever for a submission that never comes.
package kernel

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// delegationTerminalNotice decides whether a delegated child that ended in a
// non-delivering state must be reported to its delegator, and builds the body.
// Only the "assigned" phase with a parent owned by a different employee and a
// state of blocked or cancelled notifies; everything else stays silent.
func delegationTerminalNotice(childPhase, parentID, childOwner, parentOwner, childID, goal, state string) (string, bool) {
	if childPhase != "assigned" || parentID == "" || parentOwner == "" || childOwner == parentOwner {
		return "", false
	}
	if state != "blocked" && state != "cancelled" {
		return "", false
	}
	return "子任务未完成（" + state + "）：" + childID + "，目标：" + clipDelegationText(goal, delegationGoalLimit) + "，请用 work_current 查看并改派或撤回", true
}

// notifyDelegatorTerminal runs inside the transaction that moved the child to
// a non-delivering state. It inserts the handoff message for the delegator and
// returns the inbox to wake (zero value when nothing was sent). Any error rolls
// the whole transaction back.
func (k *Kernel) notifyDelegatorTerminal(ctx context.Context, tx pgx.Tx, s Scope, child Task, state string) (peerInboxAddress, error) {
	if child.FlowPhase != "assigned" {
		return peerInboxAddress{}, nil
	}
	var parentID string
	// flow_generation is NULL for tasks that were never delegated; scanning it
	// into a plain int64 failed and rolled back the caller's stop confirmation.
	var generation *int64
	if err := tx.QueryRow(ctx, "SELECT COALESCE(flow_parent,''),flow_generation FROM tasks WHERE company_id=$1 AND id=$2", s.company, child.ID).Scan(&parentID, &generation); err != nil {
		return peerInboxAddress{}, err
	}
	if parentID == "" || generation == nil {
		return peerInboxAddress{}, nil
	}
	var parentOwner string
	err := tx.QueryRow(ctx, "SELECT owner FROM tasks WHERE company_id=$1 AND id=$2 AND generation=$3", s.company, parentID, *generation).Scan(&parentOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return peerInboxAddress{}, nil
	}
	if err != nil {
		return peerInboxAddress{}, err
	}
	body, ok := delegationTerminalNotice(child.FlowPhase, parentID, child.Owner, parentOwner, child.ID, child.FlowNote, state)
	if !ok {
		return peerInboxAddress{}, nil
	}
	if err = handoffMessage(ctx, tx, s, child.Mission, parentID, child.Owner, parentOwner, body); err != nil {
		return peerInboxAddress{}, err
	}
	return peerInboxAddress{s.company, parentID}, nil
}
