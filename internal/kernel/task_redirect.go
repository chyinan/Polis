// pattern: Functional Core
// Rules for task_redirect: a delegating employee changes the goal of, or
// withdraws, a child task it delegated itself.
package kernel

import (
	"strings"

	"polis/internal/core"
)

// redirectAction is what a validated redirect request does to the child.
type redirectAction string

const (
	// redirectGoal folds a new goal into the child's flow_note.
	redirectGoal redirectAction = "redirect"
	// redirectCancel withdraws the delegation and cancels the child.
	redirectCancel redirectAction = "cancel"
)

// delegationRedirectGoalLimit bounds one redirect goal (bytes). It equals the
// requirement change body limit, so the whole goal survives the fold.
const delegationRedirectGoalLimit = requirementChangeBodyLimit

// resolveDelegationRedirect validates a redirect request and picks the action.
// Order: the caller must own the parent task (Denied); the child must be an
// assigned child of exactly that parent (Denied); a finished child cannot be
// changed (Conflict); then the goal must be well formed (Malformed). A cancel
// request needs no goal.
func resolveDelegationRedirect(parentOwner, caller, childFlowPhase, childFlowParent, parentID, childState, goal string, cancel bool) (redirectAction, error) {
	if parentOwner == "" || parentOwner != caller {
		return "", core.Denied
	}
	if childFlowPhase != "assigned" || parentID == "" || childFlowParent != parentID {
		return "", core.Denied
	}
	if childState == "completed" || childState == "cancelled" {
		return "", core.Conflict
	}
	if len(goal) > delegationRedirectGoalLimit {
		return "", core.Malformed
	}
	if cancel {
		return redirectCancel, nil
	}
	if strings.TrimSpace(goal) == "" {
		return "", core.Malformed
	}
	return redirectGoal, nil
}
