// pattern: Functional Core + transactional Imperative Shell helper
// Delegation follow-up: when a delegated child task is submitted, the
// delegating employee is told in its own peer inbox instead of having to poll
// work_current.
package kernel

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// delegationCompletionNotice decides whether a submitted task is a delegated
// child that must be reported to its delegator, and builds the message body.
// Only the "assigned" phase (see delegateTask) with a parent owned by a
// different employee notifies; every other phase behaves as before.
func delegationCompletionNotice(childPhase, parentID, childOwner, parentOwner, childID, goal string) (string, bool) {
	if childPhase != "assigned" || parentID == "" || parentOwner == "" || childOwner == parentOwner {
		return "", false
	}
	return "子任务已提交：" + childID + "，目标：" + clipDelegationText(goal, delegationGoalLimit) + "，请用 work_current 的 delegations 查看交付物", true
}

// notifyDelegator runs inside the delivery transaction right after the child
// became a candidate. It inserts the handoff message for the delegator and
// returns the inbox to wake after commit (zero value when nothing was sent).
// Any error rolls the whole submission back.
func (k *Kernel) notifyDelegator(ctx context.Context, tx pgx.Tx, s Scope, child Task) (peerInboxAddress, error) {
	if child.FlowPhase != "assigned" {
		return peerInboxAddress{}, nil
	}
	var parentID string
	var generation int64
	if err := tx.QueryRow(ctx, "SELECT COALESCE(flow_parent,''),flow_generation FROM tasks WHERE company_id=$1 AND id=$2", s.company, child.ID).Scan(&parentID, &generation); err != nil {
		return peerInboxAddress{}, err
	}
	if parentID == "" {
		return peerInboxAddress{}, nil
	}
	var parentOwner string
	err := tx.QueryRow(ctx, "SELECT owner FROM tasks WHERE company_id=$1 AND id=$2 AND generation=$3", s.company, parentID, generation).Scan(&parentOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return peerInboxAddress{}, nil
	}
	if err != nil {
		return peerInboxAddress{}, err
	}
	body, ok := delegationCompletionNotice(child.FlowPhase, parentID, child.Owner, parentOwner, child.ID, child.FlowNote)
	if !ok {
		return peerInboxAddress{}, nil
	}
	if err = handoffMessage(ctx, tx, s, child.Mission, parentID, child.Owner, parentOwner, body); err != nil {
		return peerInboxAddress{}, err
	}
	return peerInboxAddress{s.company, parentID}, nil
}
