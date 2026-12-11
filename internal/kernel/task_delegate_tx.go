// pattern: Imperative Shell
package kernel

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/taskvalidation"
)

// delegateTask runs inside TXWrite. Any error rolls the whole transaction back,
// so a rejected delegation never leaves a task, binding, workspace or message.
func (k *Kernel) delegateTask(ctx context.Context, tx pgx.Tx, b Binding, recipient, goal string, inbox *peerInboxAddress) (Receipt, error) {
	s := b.scope
	currentID, err := k.requireProductTaskWorking(ctx, tx, b)
	if err != nil {
		return Receipt{}, err
	}
	parent, err := taskRow(ctx, tx, s, currentID)
	if err != nil {
		return Receipt{}, err
	}
	if parent.Kind != core.TaskKindCompat || parent.Owner != b.employee || !delegatingPhase(parent.FlowPhase) {
		return Receipt{}, core.Denied
	}
	_, acceptance, err := readWorkerMission(ctx, tx, s, parent, true)
	if err != nil {
		return Receipt{}, err
	}
	var missionContract *taskvalidation.AcceptanceContract
	if len(acceptance) > 0 {
		var decoded *taskvalidation.AcceptanceContract
		if json.Unmarshal(acceptance, &decoded) == nil && decoded != nil && taskvalidation.ValidateContract(decoded) == nil {
			missionContract = decoded
		}
	}
	rows, err := tx.Query(ctx, "SELECT id,enabled,standby FROM employees WHERE company_id=$1 AND enabled", s.company)
	if err != nil {
		return Receipt{}, err
	}
	var candidates []delegateCandidate
	for rows.Next() {
		var c delegateCandidate
		if err = rows.Scan(&c.ID, &c.Enabled, &c.Standby); err != nil {
			rows.Close()
			return Receipt{}, err
		}
		candidates = append(candidates, c)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return Receipt{}, err
	}
	// List every row the unique index would see, whatever its state.
	ownerRows, err := tx.Query(ctx, "SELECT owner FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase='assigned' ORDER BY id", s.company, parent.ID, parent.Generation)
	if err != nil {
		return Receipt{}, err
	}
	var existingOwners []string
	for ownerRows.Next() {
		var owner string
		if err = ownerRows.Scan(&owner); err != nil {
			ownerRows.Close()
			return Receipt{}, err
		}
		existingOwners = append(existingOwners, owner)
	}
	ownerRows.Close()
	if err = ownerRows.Err(); err != nil {
		return Receipt{}, err
	}
	target, err := resolveParallelDelegation(candidates, b.employee, recipient, goal, len(existingOwners), existingOwners)
	if err != nil {
		return Receipt{}, err
	}
	if err = k.insertHandoff(ctx, tx, s, parent, target.ID, "assigned", goal, delegateContract(missionContract, goal)); err != nil {
		return Receipt{}, err
	}
	var childID string
	err = tx.QueryRow(ctx, "SELECT id FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase='assigned' AND owner=$4", s.company, parent.ID, parent.Generation, target.ID).Scan(&childID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, core.Conflict
	}
	if err != nil {
		return Receipt{}, err
	}
	if err = handoffMessage(ctx, tx, s, parent.Mission, childID, b.employee, target.ID, "已委派子任务给你："+goal); err != nil {
		return Receipt{}, err
	}
	*inbox = peerInboxAddress{s.company, childID}
	return Receipt{ID: childID, Employee: b.employee, Status: "delegated"}, nil
}
