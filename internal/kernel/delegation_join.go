// pattern: Functional Core + transactional Imperative Shell helper
// Delegation join gate: a delegating employee may not submit its own task
// while a child it handed out in this generation is still unfinished,
// otherwise the child's deliverable would be lost.
package kernel

import (
	"context"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

// delegationCancelled reports whether a child was withdrawn by its delegator.
func delegationCancelled(state string) bool {
	return state == "cancelled"
}

// openDelegations returns the IDs of children that have neither handed in a
// deliverable (candidate, completed) nor been withdrawn (cancelled), sorted
// by ID. Nil or fully finished input yields an empty result.
func openDelegations(records []delegationRecord) []string {
	open := make([]string, 0, len(records))
	for _, r := range records {
		if delegationSubmitted(r.State) || delegationCancelled(r.State) {
			continue
		}
		open = append(open, r.TaskID)
	}
	sort.Strings(open)
	return open
}

// delegationJoinConflict is the Conflict rejection returned by task_submit
// while delegated children are still open. The error data names the open
// child task IDs.
func delegationJoinConflict(open []string) error {
	rejection := newCheckpointRejection("delegated_tasks_unfinished", "有未完成的委派子任务，不能提交；请先等待、改派或撤回: "+strings.Join(open, ","))
	rejection.FailingField = "delegations"
	rejection.ExpectedPublicShape = "no ready, working or blocked delegated child tasks"
	rejection.ActualCategory = "open_delegations:" + strings.Join(open, ",")
	rejection.TransactionOutcome = "not_started"
	return peerToolError{Code: core.Conflict, Rejection: rejection}
}

// requireDelegationsJoined runs inside the delivery transaction before the
// Artifact is published. It reads the children of the current task generation
// with the same conditions as listDelegations and rejects the submission when
// any of them is still open.
func (k *Kernel) requireDelegationsJoined(ctx context.Context, tx pgx.Tx, s Scope, task Task) error {
	rows, err := tx.Query(ctx, `SELECT id,state FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase='assigned' ORDER BY id LIMIT $4`, s.company, task.ID, task.Generation, delegationListLimit)
	if err != nil {
		return err
	}
	defer rows.Close()
	var records []delegationRecord
	for rows.Next() {
		var r delegationRecord
		if err = rows.Scan(&r.TaskID, &r.State); err != nil {
			return err
		}
		records = append(records, r)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if open := openDelegations(records); len(open) > 0 {
		return delegationJoinConflict(open)
	}
	return nil
}
