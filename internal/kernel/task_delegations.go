// pattern: Functional Core + read-only Imperative Shell
// Delegation follow-up: lets a delegating employee see, through work_current,
// how each child task it handed out is doing and collect its deliverable.
package kernel

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// delegationGoalLimit bounds the goal text echoed back per child (bytes).
	delegationGoalLimit = 200
	// delegationDeliverableLimit bounds the deliverable echoed back per child (bytes).
	delegationDeliverableLimit = 2048
	// delegationListLimit is a defensive row cap; delegateChildLimit already
	// bounds open children per generation.
	delegationListLimit = 16
)

// delegationRecord is the raw read model of one delegated child task.
type delegationRecord struct {
	TaskID, Owner, State, Goal string
	Deliverable                []byte
}

// delegationView is what the delegating employee sees for one child.
type delegationView struct {
	TaskID      string `json:"task_id"`
	Owner       string `json:"owner"`
	State       string `json:"state"`
	Goal        string `json:"goal"`
	Deliverable string `json:"deliverable,omitempty"`
}

// clipDelegationText cuts s to at most limit bytes without splitting a UTF-8
// sequence and without emitting invalid UTF-8.
func clipDelegationText(s string, limit int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// delegationSubmitted reports whether a child has handed in a deliverable the
// delegator may read: only candidate and completed children qualify.
func delegationSubmitted(state string) bool {
	return state == "candidate" || state == "completed"
}

// summarizeDelegations turns raw child rows into the ordered, truncated view.
// Work in progress (ready, working, ...) never exposes its workspace.
func summarizeDelegations(records []delegationRecord) []delegationView {
	views := make([]delegationView, 0, len(records))
	for _, r := range records {
		v := delegationView{TaskID: r.TaskID, Owner: r.Owner, State: r.State, Goal: clipDelegationText(r.Goal, delegationGoalLimit)}
		if delegationSubmitted(r.State) && len(r.Deliverable) > 0 {
			v.Deliverable = clipDelegationText(string(r.Deliverable), delegationDeliverableLimit)
		}
		views = append(views, v)
	}
	sort.SliceStable(views, func(i, j int) bool { return views[i].TaskID < views[j].TaskID })
	return views
}

// handoverWithDelegations is the work_current payload of a delegating
// employee: the ordinary handover bundle plus the delegations of this
// task generation. The embedded bundle keeps its existing JSON shape.
type handoverWithDelegations struct {
	HandoverBundle
	Delegations []delegationView `json:"delegations"`
}

// listDelegations reads the children delegated by the current task in its
// current generation. It is read-only and scoped to the caller's company.
func (k *Kernel) listDelegations(ctx context.Context, b Binding, h HandoverBundle) ([]delegationView, error) {
	rows, err := k.pool.Query(ctx, `SELECT t.id,t.owner,t.state,t.flow_note,COALESCE(w.digest,'')
FROM tasks t LEFT JOIN worker_workspaces w ON w.company_id=t.company_id AND w.task_id=t.id
WHERE t.company_id=$1 AND t.flow_parent=$2 AND t.flow_generation=$3 AND t.flow_phase='assigned'
ORDER BY t.id LIMIT $4`, b.scope.company, h.Task.ID, h.Task.Generation, delegationListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []delegationRecord
	for rows.Next() {
		var r delegationRecord
		var digest string
		if err = rows.Scan(&r.TaskID, &r.Owner, &r.State, &r.Goal, &digest); err != nil {
			return nil, err
		}
		if delegationSubmitted(r.State) && digest != "" {
			if content, readErr := readBlob(k.root, b.scope.company, digest); readErr == nil {
				r.Deliverable = content
			}
		}
		records = append(records, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return summarizeDelegations(records), nil
}

// workCurrentResult builds the work_current result. Only a product employee
// session that is neither read-only nor a maintenance session sees
// delegations, and only when it has delegated something; every other caller
// gets the unchanged handover bundle. A failed delegation lookup never fails
// work_current itself.
func (t EmployeeTools) workCurrentResult(ctx context.Context, h HandoverBundle, err error) (ToolResult, error) {
	if err != nil || !t.ProductSurface || t.ReadOnly || t.Maintenance != nil || t.Kernel == nil {
		return ToolResult{Data: h}, err
	}
	views, listErr := t.Kernel.listDelegations(ctx, t.Binding, h)
	if listErr != nil || len(views) == 0 {
		return ToolResult{Data: h}, nil
	}
	return ToolResult{Data: handoverWithDelegations{HandoverBundle: h, Delegations: views}}, nil
}
