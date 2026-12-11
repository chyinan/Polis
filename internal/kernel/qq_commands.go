package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"polis/internal/core"
	"polis/internal/organization"
	"strings"
	"time"
)

const qqHelp = "我是公司的联络员。发“状态”查看进展，直接描述新任务，或发“@员工姓名 指导内容”定向转交。"

func (k *Kernel) relayQQ(ctx context.Context, b qqBinding, router QQRouter) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var id, body, response, target, caseID, instruction string
		var sent bool
		var created time.Time
		err := k.pool.QueryRow(ctx, `SELECT id,body,response,target,COALESCE(case_id,''),COALESCE(instruction_id,''),replied,created_at FROM qq_commands
 WHERE company_id=$1 AND binding=$2 AND NOT finished AND next_try<=now() ORDER BY replied,next_try LIMIT 1`, b.Company, fingerprint(b)).Scan(&id, &body, &response, &target, &caseID, &instruction, &sent, &created)
		if err != nil {
			continue
		}
		if response == "" {
			err = k.routeBoss(ctx, b, id, body, router)
			if err != nil {
				k.delayQQ(ctx, b, id)
			}
			continue
		}
		if sent {
			response = ""
			if caseID != "" {
				c, e := k.GetMaintenanceCase(ctx, b.Company, caseID)
				if e == nil && (c.Status == "rejected" || c.Status == "failed" || c.TrialStatus == "failed" || c.TrialStatus == "promoted" || (!c.IsEvolution && c.Status == "approved")) {
					response = fmt.Sprintf("任务 %s · %s %s\n%s", c.ID[:8], c.Status, c.TrialStatus, c.InspectionSummary)
				}
			} else if instruction != "" {
				_ = k.pool.QueryRow(ctx, "SELECT e.display_name||' 回复：'||r.reply FROM instruction_replies r JOIN employees e ON e.company_id=r.company_id AND e.id=r.employee_id WHERE r.company_id=$1 AND r.instruction_id=$2", b.Company, instruction).Scan(&response)
			} else if target != "" {
				mission, _ := k.ActiveMissionID(ctx, b.Company)
				if mission != "" {
					if !k.qqBound(ctx, b) {
						continue
					}
					item, e := k.TXCreateOperatorInstruction(ctx, Scope{b.Company}, OperatorInstructionInput{MissionID: mission, EmployeeID: target, Content: body}, "qq-"+fingerprint(id))
					if e == nil {
						_, _ = k.pool.Exec(ctx, "UPDATE qq_commands SET instruction_id=$3 WHERE company_id=$1 AND id=$2", b.Company, id, item.ID)
					}
				}
			}
			if response == "" {
				k.delayQQ(ctx, b, id)
				continue
			}
		}
		if !k.qqBound(ctx, b) {
			continue
		}
		routes, e := k.loadEnabledNotificationRoutes(ctx, b.Company, "qq_official")
		if e != nil || len(routes) != 1 || routes[0].Destination != b.Owner {
			continue
		}
		if r := []rune(response); len(r) > 1200 {
			response = string(r[:1200])
		}
		payload := map[string]any{"content": response}
		if time.Since(created) < 4*time.Minute {
			payload["msg_id"] = id
			payload["msg_seq"] = 1
			if sent {
				payload["msg_seq"] = 2
			}
		}
		data, _ := json.Marshal(payload)
		state, code, _ := sendQQOfficialNotification(ctx, b.Company, routes[0], data, k)
		if state != "delivered" {
			k.qqStatus(ctx, b, "回信待重试 · "+code)
			k.delayQQ(ctx, b, id)
			continue
		}
		k.qqStatus(ctx, b, "已连接")
		_, _ = k.pool.Exec(ctx, "UPDATE qq_commands SET replied=true,finished=$3 WHERE company_id=$1 AND id=$2", b.Company, id, sent || target == "")
	}
}
func (k *Kernel) delayQQ(ctx context.Context, b qqBinding, id string) {
	_, _ = k.pool.Exec(ctx, "UPDATE qq_commands SET next_try=now()+interval '1 minute' WHERE company_id=$1 AND id=$2", b.Company, id)
}

const bindingCheck = `SELECT EXISTS(SELECT 1 ` + qqEnabled + ` AND r.company_id=$1 AND r.destination=$2 AND r.config->>'appId'=$3 AND COALESCE((r.config->>'sandbox')::boolean,false)=$4)`

func (k *Kernel) qqBound(ctx context.Context, b qqBinding) bool {
	var ok bool
	return k.pool.QueryRow(ctx, bindingCheck, b.Company, b.Owner, b.App, b.Sandbox).Scan(&ok) == nil && ok
}
func (k *Kernel) routeBoss(ctx context.Context, b qqBinding, id, body string, router QQRouter) error {
	if !k.qqBound(ctx, b) {
		return errors.New("QQ binding changed")
	}
	company, err := k.CompanyDetails(ctx, b.Company)
	if err != nil {
		return err
	}
	kind, target, response := "", "", qqHelp
	switch {
	case len(body) > core.MaxContent:
		response = "请把任务拆成较短的消息。"
	case body == "帮助" || body == "/help":
	case body == "状态" || body == "/status":
		kind = "status"
	case strings.HasPrefix(body, "@"):
		name, rest, ok := strings.Cut(strings.TrimPrefix(body, "@"), " ")
		if ok && strings.TrimSpace(rest) != "" {
			for _, e := range company.Roster {
				if name == e.DisplayName || name == e.ID {
					if target != "" {
						target = ""
						break
					}
					target = e.ID
					kind = "instruction"
				}
			}
		}
	default:
		roster, _ := json.Marshal(company.Roster)
		kind, target, err = router(ctx, b.Company, "Company: "+company.Name+"\nRoster: "+string(roster)+"\nBoss: "+body)
		if err != nil {
			slog.Warn("QQ liaison routing failed", "company", b.Company, "error", err)
			response = "联络员模型暂不可用。可使用 @员工姓名 指导内容，或稍后重发。"
			kind = ""
		}
	}
	_, err = k.TXWrite(ctx, Scope{b.Company}, nil, "qq-"+fingerprint([]string{b.App, id}), "qq.command", id, func(tx pgx.Tx) (Receipt, error) {
		var authorized bool
		if err := tx.QueryRow(ctx, bindingCheck, b.Company, b.Owner, b.App, b.Sandbox).Scan(&authorized); err != nil || !authorized {
			return Receipt{}, errors.New("QQ binding changed")
		}
		var caseID, instID, assigned string
		var member organization.EmployeeDraft
		for _, e := range company.Roster {
			if e.ID == target {
				member = e
			}
		}
		switch {
		case kind == "status":
			var title string
			if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT title FROM missions WHERE company_id=$1 AND state='active'),'当前空闲')`, b.Company).Scan(&title); err != nil {
				return Receipt{}, err
			}
			response = company.Name + " · " + title
			if company.SelfEvolution {
				var digest string
				if err := tx.QueryRow(ctx, `SELECT COALESCE(string_agg(item,chr(10)), '') FROM (SELECT title||' · '||CASE WHEN trial_status='promoted' THEN '已采纳' WHEN status='failed' THEN '失败' WHEN status='candidate' THEN '审核中' WHEN status='approved' THEN '通过审核' WHEN status='no_change' THEN '本轮无改动' ELSE '处理中' END||' '||left(candidate_commit,8) AS item FROM maintenance_cases WHERE company_id=$1 ORDER BY updated_at DESC LIMIT 3) recent`, b.Company).Scan(&digest); err != nil {
					return Receipt{}, err
				}
				response += "\n" + digest
			}
			for _, e := range company.Roster {
				response += "\n" + e.DisplayName + " · " + e.ID
			}
		case member.ID != "" && (kind == "task" || kind == "instruction"):
			assigned = member.ID
			if company.SelfEvolution && kind == "task" {
				if member.ManagerID != "" {
					assigned = member.ManagerID
				}
				var lead string
				err := tx.QueryRow(ctx, `SELECT m.display_name FROM employees m WHERE m.company_id=$1 AND m.enabled AND m.id=$2 AND EXISTS(SELECT 1 FROM employees e WHERE e.company_id=m.company_id AND e.manager_id=m.id AND e.enabled AND NOT e.standby)`, b.Company, assigned).Scan(&lead)
				if errors.Is(err, pgx.ErrNoRows) {
					assigned = ""
					response = "请指定有执行员工的直属负责人，或用 @姓名 发送指导。"
					break
				}
				if err != nil {
					return Receipt{}, err
				}
				caseID = newID()
				title := []rune(body)
				if len(title) > 40 {
					title = title[:40]
				}
				_, err = tx.Exec(ctx, "INSERT INTO maintenance_cases(company_id,id,title,description,category) VALUES($1,$2,$3,$4,'request')", b.Company, caseID, "QQ · "+string(title), body)
				if err != nil {
					return Receipt{}, err
				}
				response = "已将原任务排入 " + lead + " 的改进队列，编号 " + caseID[:8] + "。"
			} else {
				instID = newID()
				tag, err := tx.Exec(ctx, `INSERT INTO operator_instructions(company_id,id,mission_id,employee_id,content,state)
 SELECT $1,$2,id,$3,$4,'pending' FROM missions WHERE company_id=$1 AND state='active'`, b.Company, instID, target, body)
				if err != nil {
					return Receipt{}, err
				}
				response = "已转交 " + member.DisplayName + "，等员工回复。"
				if tag.RowsAffected() == 0 {
					instID = ""
					response = "已排队，使命启动后转交 " + member.DisplayName + "。"
				}
			}
		}
		_, err := tx.Exec(ctx, `UPDATE qq_commands SET response=$3,target=$4,case_id=NULLIF($5,''),instruction_id=NULLIF($6,'') WHERE company_id=$1 AND id=$2`, b.Company, id, response, assigned, caseID, instID)
		return Receipt{ID: id, Status: "routed"}, err
	})
	return err
}
func (k *Kernel) QQCaseManager(ctx context.Context, company, id string) (string, error) {
	var target string
	err := k.pool.QueryRow(ctx, "SELECT COALESCE((SELECT target FROM qq_commands WHERE company_id=$1 AND case_id=$2),'')", company, id).Scan(&target)
	return target, err
}
