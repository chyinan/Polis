// pattern: Functional Core
// Rules for task_delegate: a working product employee hands one sub-goal to a
// teammate in the same mission.
package kernel

import (
	"strings"

	"polis/internal/core"
	"polis/internal/taskvalidation"
)

// delegateChildLimit bounds the open delegations of one task generation: at
// most 4 parallel children, one per teammate. The employee_delegation_once
// unique index (migration 00029) enforces one 'assigned' child per
// (parent, generation, owner), so the per-teammate rule cannot be bypassed.
const delegateChildLimit = 4

// delegateCandidate is one employee a task could be delegated to.
type delegateCandidate struct {
	ID               string
	Enabled, Standby bool
}

// resolveDelegation validates a delegation request and selects the recipient.
// Order: malformed input, unreachable recipient, duplicate recipient, then the
// child limit. It does not know who already holds a child; use
// resolveParallelDelegation when the existing owners are available.
func resolveDelegation(candidates []delegateCandidate, sender, recipient, goal string, existingChildren int) (delegateCandidate, error) {
	return resolveParallelDelegation(candidates, sender, recipient, goal, existingChildren, nil)
}

// resolveParallelDelegation is resolveDelegation plus the duplicate-recipient
// rule: existingOwners lists the teammates that already hold an assigned child
// of this task generation, and each teammate may hold at most one.
func resolveParallelDelegation(candidates []delegateCandidate, sender, recipient, goal string, existingChildren int, existingOwners []string) (delegateCandidate, error) {
	if strings.TrimSpace(goal) == "" || len(goal) > core.MaxContent {
		return delegateCandidate{}, core.Malformed
	}
	if recipient == "" || recipient == peerBroadcastRecipient || recipient == sender {
		return delegateCandidate{}, core.Malformed
	}
	var target delegateCandidate
	found := false
	for _, c := range candidates {
		if c.ID == recipient {
			target, found = c, true
			break
		}
	}
	if !found || !target.Enabled || target.Standby {
		return delegateCandidate{}, core.OutOfScope
	}
	for _, owner := range existingOwners {
		if owner == recipient {
			return delegateCandidate{}, core.Conflict
		}
	}
	if existingChildren >= delegateChildLimit {
		return delegateCandidate{}, core.Conflict
	}
	return target, nil
}

// delegatingPhase reports whether a task in this flow phase may delegate.
// Supervisor plan/review work and specialist assessments never do.
func delegatingPhase(phase string) bool {
	return phase == "" || phase == "work" || phase == "assigned" || phase == "revision"
}

// delegateContract chooses the acceptance contract of a delegated task: the
// mission's own contract, or else a text contract on the goal's first line.
func delegateContract(mission *taskvalidation.AcceptanceContract, goal string) taskvalidation.AcceptanceContract {
	if mission != nil {
		return *mission
	}
	line := strings.TrimSpace(goal)
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if len(line) > 200 {
		line = line[:200]
	}
	line = strings.ToValidUTF8(line, "")
	// Placeholders are reserved for mission and task identities.
	line = strings.ReplaceAll(strings.ReplaceAll(line, "{{", "{ {"), "}}", "} }")
	return taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{line}}
}
