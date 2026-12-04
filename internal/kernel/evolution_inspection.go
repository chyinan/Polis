package kernel

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

// A worker that exits without a submission normally leaves a blocked task.
// Release that slot only for an autonomous case, and only after every session
// of that mission has stopped. Normal missions retain their manual retry path.
func prepareEvolutionDispatch(ctx context.Context, tx pgx.Tx, s Scope, state EvolutionState) (bool, error) {
	if state.PendingCaseID != "" || (state.Failures > 0 && state.NextAttemptAt != nil && time.Now().Before(*state.NextAttemptAt)) {
		return false, nil
	}
	var caseID, mission, employee string
	var blocked bool
	err := tx.QueryRow(ctx, `SELECT c.id,c.mission_id,c.employee_id,
c.auto_attempt_status='failed' OR EXISTS(SELECT 1 FROM tasks t WHERE t.company_id=c.company_id AND t.mission_id=c.mission_id AND t.state='blocked')
FROM maintenance_cases c JOIN missions m ON m.company_id=c.company_id AND m.id=c.mission_id
WHERE c.company_id=$1 AND c.is_evolution AND m.state='active' AND c.auto_attempt_status<>'claimed'
AND NOT EXISTS (SELECT 1 FROM worker_sessions w JOIN tasks t ON t.company_id=w.company_id AND t.id=w.task_id
 WHERE t.company_id=c.company_id AND t.mission_id=c.mission_id AND w.state<>'stopped')`, s.company).Scan(&caseID, &mission, &employee, &blocked)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	ready, err := hasEvolutionTeam(ctx, tx, s.company, employee)
	if err != nil {
		return false, err
	}
	if ready && !blocked {
		return true, nil
	}
	reason := "manager_unavailable"
	if blocked {
		reason = "worker_blocked"
	}
	if caseID != "" {
		if err = closeEvolutionWork(ctx, tx, s, caseID, mission, "failed", reason); err != nil {
			return false, err
		}
	}
	if err = evolutionCooldown(ctx, tx, s.company, reason); err != nil {
		return false, err
	}
	return false, appendEvent(ctx, tx, s, "maintenance.evolution.wait", Receipt{ID: caseID, Status: reason})
}

func createEvolutionInspection(ctx context.Context, tx pgx.Tx, s Scope) (string, error) {
	var occupied bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))
OR EXISTS(SELECT 1 FROM maintenance_cases WHERE company_id=$1 AND auto_attempt_status='claimed')`, s.company).Scan(&occupied)
	if err != nil || occupied {
		return "", err
	}
	var count int64
	err = tx.QueryRow(ctx, `SELECT count(*) FROM maintenance_cases WHERE company_id=$1 AND category='evolution'`, s.company).Scan(&count)
	if err != nil {
		return "", err
	}
	rows, err := tx.Query(ctx, `SELECT left(title,80),status,COALESCE(NULLIF(trial_status,''),status),
 COALESCE(NULLIF(trial_reason,''),auto_attempt_reason),inspection_summary
 FROM maintenance_cases WHERE company_id=$1 AND is_evolution ORDER BY updated_at DESC,id LIMIT 3`, s.company)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var recent []string
	for rows.Next() {
		var title, status, displayStatus, reason, summary string
		if err := rows.Scan(&title, &status, &displayStatus, &reason, &summary); err != nil {
			return "", err
		}
		preview := []rune(evolutionOutcome(status, summary))
		if len(preview) > 160 {
			preview = preview[:160]
		}
		recent = append(recent, title+" · "+displayStatus+" · "+reason+" "+string(preview))
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	previous := strings.Join(recent, "\n")
	areas := []string{"任务交接与恢复", "任务验收与证据", "工具调用与错误处理", "会话压缩与工作上下文", "员工进程生命周期", "指派与负责人审核"}
	area := areas[count%int64(len(areas))]
	description := "先读取老板指导，优先处理仍未解决的用户可见问题和长期目标。避免反复微调边缘错误码。没有对应问题时检查当前 Polis Go 后端的" + area + "。选一个可复现、影响实际使用的问题，说明触发输入和预期结果。新增独立命名的回归测试，证明基线失败而候选通过。只改相关实现，保留现有测试和权限边界。若检查后没有可证实的问题，调用 evolution_no_change 说明已检查的路径和结论。"
	if previous != "" {
		description += "\n近期检查记录\n" + previous
	}
	id := newID()
	_, err = tx.Exec(ctx, `INSERT INTO maintenance_cases(company_id,id,title,description,category,is_evolution)
VALUES($1,$2,$3,$4,'evolution',true)`, s.company, id, "检查"+area, description)
	return id, err
}

func closeEvolutionWork(ctx context.Context, tx pgx.Tx, s Scope, caseID, mission, status, summary string) error {
	missionState, taskState, event := "cancelled", "cancelled", "mission.cancel"
	if status == "no_change" {
		missionState, taskState, event = "succeeded", "completed", "mission.succeeded"
	}
	_, err := tx.Exec(ctx, `UPDATE maintenance_cases SET status=$3,inspection_summary=$4,updated_at=now() WHERE company_id=$1 AND id=$2 AND is_evolution`, s.company, caseID, status, summary)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE missions SET state=$3 WHERE company_id=$1 AND id=$2`, s.company, mission, missionState); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE tasks SET state=$3 WHERE company_id=$1 AND mission_id=$2 AND state NOT IN ('completed','cancelled')`, s.company, mission, taskState); err != nil {
		return err
	}
	return appendEvent(ctx, tx, s, event, Receipt{ID: mission, Status: missionState})
}

// Only a proactive inspection can conclude without a patch. Explicit requests
// and incidents continue through normal verification and supervisor review.
func (k *Kernel) FinishEvolutionInspectionForWorker(ctx context.Context, b Binding, caseID, summary, requestID string) error {
	summary = strings.TrimSpace(summary)
	if summary == "" || !validMaintenanceText(summary, core.MaxContent) {
		return core.Malformed
	}
	_, err := k.TXWrite(ctx, b.scope, &b, requestID, "maintenance.evolution.no_change", []string{caseID, summary}, func(tx pgx.Tx) (Receipt, error) {
		c, err := maintenanceWorkerCase(ctx, tx, b, caseID)
		if errors.Is(err, core.OutOfScope) {
			var phase string
			c, phase, err = supervisorMaintenanceCase(ctx, tx, b, caseID)
			if err == nil && phase != "plan" {
				return Receipt{}, core.Denied
			}
		}
		if err != nil {
			return Receipt{}, err
		}
		if !c.IsEvolution || c.Category != "evolution" || (c.Status != "queued" && c.Status != "verification_failed") {
			return Receipt{}, core.Denied
		}
		if err = closeEvolutionWork(ctx, tx, b.scope, c.ID, c.MissionID, "no_change", summary); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: c.ID, Status: "no_change"}, evolutionCooldown(ctx, tx, b.scope.company, "no_change")
	})
	return err
}
