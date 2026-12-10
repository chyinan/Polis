// Tools available within a product employee's assigned mission.
package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

const instructionScope = ` FROM operator_instructions i JOIN tasks t ON t.company_id=i.company_id
JOIN companies c ON c.id=i.company_id WHERE i.company_id=$1 AND t.id=$2 AND (i.employee_id IS NULL OR i.employee_id=$3)
AND (i.task_id IS NULL OR i.task_id=t.id) AND (i.mission_id=t.mission_id OR (c.self_evolution AND i.task_id IS NULL))
AND i.state='pending' `

func (t EmployeeTools) callMissionTool(ctx context.Context, name, key string, raw []byte) (ToolResult, error) {
	k, b := t.Kernel, t.Binding
	company := b.scope.company
	switch name {
	case "instruction_reply":
		var a struct{ ID, Reply string }
		if strictArgs(raw, &a) != nil || strings.TrimSpace(a.Reply) == "" || len(a.Reply) > core.MaxContent {
			return ToolResult{}, core.Malformed
		}
		receipt, err := k.TXWrite(ctx, b.scope, &b, key, "operator.instruction.received", a, func(tx pgx.Tx) (Receipt, error) {
			var id string
			err := tx.QueryRow(ctx, `INSERT INTO instruction_replies(company_id,instruction_id,employee_id,session_id,reply)
 SELECT i.company_id,i.id,$3,$5,$6 `+instructionScope+` AND i.id=$4
 ON CONFLICT(company_id,instruction_id,employee_id) DO UPDATE SET reply=instruction_replies.reply RETURNING instruction_id`, company, b.task, b.employee, a.ID, b.session, a.Reply).Scan(&id)
			return Receipt{ID: id, Employee: b.employee, Status: "received"}, err
		})
		return ToolResult{Receipt: &receipt}, err
	case "team_list":
		if err := strictArgs(raw, &struct{}{}); err != nil {
			return ToolResult{}, err
		}
		v, err := k.CompanyDetails(ctx, company)
		return ToolResult{Data: v.Roster}, err
	case "skills_list", "mcp_list":
		var a struct {
			Cursor string `json:"cursor"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		if name == "skills_list" {
			v, e := k.TXListVisibleSkills(ctx, company, b.employee, a.Cursor, 32)
			return ToolResult{Data: v}, e
		}
		v, e := k.TXListVisibleTools(ctx, company, b.employee, a.Cursor, 32)
		return ToolResult{Data: v}, e
	case "skill_load":
		var a struct {
			ID string `json:"skill_id"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		v, e := k.TXLoadSkill(ctx, company, b.task, b.employee, a.ID)
		return ToolResult{Data: v}, e
	case "skill_reference":
		var a struct {
			ID        string `json:"skill_id"`
			Reference string `json:"reference"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		v, e := k.TXReadSkillReference(ctx, company, b.task, b.employee, a.ID, a.Reference)
		return ToolResult{Data: v}, e
	case "mcp_describe":
		var a struct {
			Handle string `json:"handle"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		v, e := k.TXDescribeVisibleTool(ctx, company, b.employee, a.Handle)
		return ToolResult{Data: v}, e
	case "mcp_call":
		var a struct {
			Handle    string          `json:"handle"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		var id string
		err := k.pool.QueryRow(ctx, "SELECT id FROM employee_capability_bindings WHERE company_id=$1 AND employee_id=$2 AND status='approved'", company, b.employee).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ToolResult{}, core.Denied
		}
		if err != nil {
			return ToolResult{}, err
		}
		v, e := k.TXCallMCPTool(ctx, ToolCallRequest{CompanyID: company, TaskID: b.task, EmployeeID: b.employee, BindingID: id, SessionID: b.session, SessionEpoch: b.epoch, SessionIncarnation: b.incarnation, Handle: a.Handle, Arguments: a.Arguments, PolicyRevision: toolCallPolicyRevision, IdempotencyKey: key})
		return ToolResult{Data: v}, e
	case "peer_send":
		var a struct {
			Body                string `json:"body"`
			Recipient           string `json:"recipient,omitempty"`
			ChangesRequirements bool   `json:"changes_requirements,omitempty"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		if strings.TrimSpace(a.Body) == "" || len(a.Body) > core.MaxContent {
			return ToolResult{}, core.Malformed
		}
		var inboxes []peerInboxAddress
		receipt, err := k.TXWrite(ctx, b.scope, &b, key, "mission.peer.sent", a, func(tx pgx.Tx) (Receipt, error) {
			inboxes = nil
			rows, e := tx.Query(ctx, `SELECT peer.id,peer.owner,peer.state,me.mission_id FROM tasks me JOIN tasks peer ON peer.company_id=me.company_id AND peer.mission_id=me.mission_id AND peer.kind='compat' AND peer.owner<>me.owner JOIN employees emp ON emp.company_id=peer.company_id AND emp.id=peer.owner AND emp.enabled AND NOT emp.standby WHERE me.company_id=$1 AND me.id=$2 AND me.state='working' ORDER BY (peer.flow_parent=me.flow_parent AND peer.flow_generation=me.flow_generation) DESC NULLS LAST,(peer.state='working') DESC,(peer.state='ready') DESC,peer.id`, company, b.task)
			if e != nil {
				return Receipt{}, e
			}
			var candidates []peerCandidate
			for rows.Next() {
				var c peerCandidate
				if e = rows.Scan(&c.task, &c.owner, &c.state, &c.mission); e != nil {
					rows.Close()
					return Receipt{}, e
				}
				candidates = append(candidates, c)
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return Receipt{}, e
			}
			targets, e := resolvePeerRecipients(candidates, b.employee, a.Recipient, a.ChangesRequirements)
			if e != nil {
				return Receipt{}, e
			}
			kind := "fyi"
			if a.ChangesRequirements {
				kind = "request"
			}
			var first Receipt
			for i, c := range targets {
				id := newID()
				tag, e := tx.Exec(ctx, `INSERT INTO messages(company_id,id,mission_id,task_id,sender,recipient,kind,body) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, company, id, c.mission, c.task, b.employee, c.owner, kind, a.Body)
				if e != nil {
					return Receipt{}, e
				}
				if tag.RowsAffected() != 1 {
					return Receipt{}, core.OutOfScope
				}
				r := Receipt{ID: id, Employee: b.employee, Status: "persisted"}
				if i == 0 {
					first = r
				} else if e = appendEvent(ctx, tx, b.scope, "mission.peer.sent", r); e != nil {
					// Delivery joins each message to its own mission.peer.sent event.
					return Receipt{}, e
				}
				inboxes = append(inboxes, peerInboxAddress{company, c.task})
			}
			return first, nil
		})
		if err == nil {
			for _, inbox := range inboxes {
				k.peerWaiters.notify(inbox)
			}
		}
		return ToolResult{Receipt: &receipt}, err
	case "task_delegate":
		// Maintenance engineers and plan/review supervisors never delegate.
		if t.Maintenance != nil {
			return ToolResult{}, core.Denied
		}
		var a struct {
			Recipient string `json:"recipient"`
			Goal      string `json:"goal"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		var inbox peerInboxAddress
		receipt, err := k.TXWrite(ctx, b.scope, &b, key, "mission.task.delegated", a, func(tx pgx.Tx) (Receipt, error) {
			inbox = peerInboxAddress{}
			return k.delegateTask(ctx, tx, b, a.Recipient, a.Goal, &inbox)
		})
		if err == nil && inbox != (peerInboxAddress{}) {
			k.peerWaiters.notify(inbox)
		}
		return ToolResult{Receipt: &receipt}, err
	case "task_redirect":
		// Maintenance engineers and plan/review supervisors never redirect.
		if t.Maintenance != nil {
			return ToolResult{}, core.Denied
		}
		var a struct {
			TaskID string `json:"task_id"`
			Goal   string `json:"goal"`
			Cancel bool   `json:"cancel"`
		}
		if err := strictArgs(raw, &a); err != nil {
			return ToolResult{}, err
		}
		if strings.TrimSpace(a.TaskID) == "" {
			return ToolResult{}, core.Malformed
		}
		var inbox peerInboxAddress
		receipt, err := k.TXWrite(ctx, b.scope, &b, key, "mission.task.redirected", a, func(tx pgx.Tx) (Receipt, error) {
			inbox = peerInboxAddress{}
			return k.redirectTask(ctx, tx, b, a.TaskID, a.Goal, a.Cancel, &inbox)
		})
		if err == nil && inbox != (peerInboxAddress{}) {
			k.peerWaiters.notify(inbox)
		}
		return ToolResult{Receipt: &receipt}, err
	case "peer_receive":
		if err := strictArgs(raw, &struct{}{}); err != nil {
			return ToolResult{}, err
		}
		return t.receivePeerMessage(ctx, key)
	}
	return ToolResult{}, core.Malformed
}
