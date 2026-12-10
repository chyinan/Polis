package kernel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

const evolutionResumeMarker = "[auto-resume:passed-candidate]"

// A worker that exits without a submission normally leaves a blocked task.
// Release that slot only for an autonomous case, and only after every session
// of that mission has stopped. Normal missions retain their manual retry path.
func prepareEvolutionDispatch(ctx context.Context, tx pgx.Tx, s Scope, state EvolutionState) (bool, error) {
	if state.PendingCaseID != "" || (state.Failures > 0 && state.NextAttemptAt != nil && time.Now().Before(*state.NextAttemptAt)) {
		return false, nil
	}
	var caseID, mission, employee string
	var blocked, passedCandidate bool
	err := tx.QueryRow(ctx, `SELECT c.id,c.mission_id,c.employee_id,
c.auto_attempt_status='failed' OR EXISTS(SELECT 1 FROM tasks t WHERE t.company_id=c.company_id AND t.mission_id=c.mission_id AND t.state='blocked'),
c.status='candidate' AND c.passed
FROM maintenance_cases c JOIN missions m ON m.company_id=c.company_id AND m.id=c.mission_id
WHERE c.company_id=$1 AND c.is_evolution AND m.state='active' AND c.auto_attempt_status<>'claimed'
AND NOT EXISTS (SELECT 1 FROM worker_sessions w JOIN tasks t ON t.company_id=w.company_id AND t.id=w.task_id
 WHERE t.company_id=c.company_id AND t.mission_id=c.mission_id AND w.state<>'stopped')`, s.company).Scan(&caseID, &mission, &employee, &blocked, &passedCandidate)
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
	// A candidate that already passed verification must not be discarded just
	// because a review worker blocked. Re-dispatch the blocked tasks once.
	if ready && blocked && passedCandidate && caseID != "" {
		tag, err := tx.Exec(ctx, `UPDATE tasks SET state='ready',flow_note=flow_note||chr(10)||$3
WHERE company_id=$1 AND mission_id=$2 AND state='blocked' AND position($3 in flow_note)=0`, s.company, mission, evolutionResumeMarker)
		if err != nil {
			return false, err
		}
		if tag.RowsAffected() > 0 {
			return true, appendEvent(ctx, tx, s, "maintenance.evolution.resume", Receipt{ID: caseID, Status: "passed_candidate_resumed"})
		}
	}
	reason := "manager_unavailable"
	summary := reason
	if blocked {
		reason = "worker_blocked"
		summary = reason
		if ready && caseID != "" {
			// A single runtime interruption must not void the whole round:
			// release the blocked tasks while they are within the retry limit.
			retried, most, rerr := releaseBlockedEvolutionTasks(ctx, tx, s, mission)
			if rerr != nil {
				return false, rerr
			}
			if retried {
				return true, appendEvent(ctx, tx, s, "maintenance.evolution.retry_blocked", Receipt{ID: caseID, Status: "retry"})
			}
			if most > evolutionBlockedRetryLimit {
				summary = evolutionBlockedSummaryWithCause(most, evolutionBlockedRetryLimit, evolutionBlockedCauses(ctx, tx, s, mission))
			}
		}
	}
	if caseID != "" {
		if err = closeEvolutionWork(ctx, tx, s, caseID, mission, "failed", summary); err != nil {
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
 FROM maintenance_cases WHERE company_id=$1 AND is_evolution ORDER BY updated_at DESC,id LIMIT 15`, s.company)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var recent []string
	var records []evolutionRecord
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
		records = append(records, evolutionRecord{Title: title, Status: displayStatus, Reason: evolutionRecordReason(reason, summary), Summary: evolutionOutcome(status, summary)})
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	previous := strings.Join(recent, "\n")
	guidance, guidanceIDs, err := evolutionGuidance(ctx, tx, s.company)
	if err != nil {
		return "", err
	}
	description := ""
	if guidance != "" {
		description = "老板指导（最高优先级，必须逐条落实，不得只回复确认）：\n" + guidance + "\n"
	}
	description += evolutionInspectionBrief(previous, evolutionHistoryDigest(records))
	if len(guidanceIDs) > 0 {
		// Promotion marks exactly these instructions applied.
		description += "\n" + guidanceMarker + strings.Join(guidanceIDs, ",")
	}
	id := newID()
	_, err = tx.Exec(ctx, `INSERT INTO maintenance_cases(company_id,id,title,description,category,is_evolution)
VALUES($1,$2,$3,$4,'evolution',true)`, s.company, id, fmt.Sprintf("自主分析 #%d", count+1), description)
	return id, err
}

// The inspection has no preset area: rotating a fixed list of subsystems kept
// autonomous work on small repairs. The employee chooses the most valuable
// gap itself, and either evidence path can promote the result.
func evolutionInspectionBrief(previous, digest string) string {
	description := "本轮没有预设方向。先读取老板指导并逐条落实仍未完成的部分；指导全部完成后再自主选题。" +
		"动态分析项目现状：阅读 README.md、AGENTS.md 中的目标与架构说明（docs/、spec/ 存在时一并阅读），检索源码中的 TODO、未完成功能与桩实现，梳理模块结构与重复路径，找出测试覆盖缺口。" +
		"列出候选问题，按对 Polis 实际能力的价值排序，选出本轮最值得做的一项，并在规划中写明分析过程与选择理由。" +
		"优先补齐缺失的能力与架构缺陷，例如终端命令执行、员工动态并行协作与高效通信、动态任务目标、工作流编排与整体架构优化，而不是反复微调边缘错误码。" +
		"结合近期检查记录避开刚做过或刚失败的方向；若同一方向已连续修补，换一个更有价值的问题。" +
		"可以新增功能、重构模块、跨包调整接口，改动规模与目标相称即可，保留现有测试、凭据与权限边界。" +
		"交付必须带新的独立命名测试，任选一种证据：修复缺陷时证明基线失败而候选通过；新增功能或重构时，新增独立命名测试在候选通过且基线全部通过。" +
		"只有确实找不到值得做的改进时，才调用 evolution_no_change 说明已检查的路径、结论和建议的后续方向。"
	if digest != "" {
		description += "\n近期结果统计\n" + digest
	}
	if previous != "" {
		description += "\n近期检查记录\n" + previous
	}
	return description
}

const guidanceMarker = "本轮指导编号："

// evolutionGuidance returns the company's pending operator instructions
// so that the boss's direction shapes topic selection, not only execution.
func evolutionGuidance(ctx context.Context, tx pgx.Tx, company string) (string, []string, error) {
	rows, err := tx.Query(ctx, `SELECT id,content FROM operator_instructions WHERE company_id=$1 AND state='pending'
ORDER BY created_at DESC,id DESC LIMIT 5`, company)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var notes, ids []string
	for rows.Next() {
		var id, content string
		if err := rows.Scan(&id, &content); err != nil {
			return "", nil, err
		}
		if text := []rune(strings.TrimSpace(content)); len(text) > 0 {
			if len(text) > 1200 {
				text = text[:1200]
			}
			notes = append(notes, "- "+string(text))
			ids = append(ids, id)
		}
	}
	return strings.Join(notes, "\n"), ids, rows.Err()
}

// applyEvolutionGuidance marks the instructions recorded in a promoted case.
func applyEvolutionGuidance(ctx context.Context, tx pgx.Tx, company, caseID string) error {
	var description string
	if err := tx.QueryRow(ctx, `SELECT description FROM maintenance_cases WHERE company_id=$1 AND id=$2`, company, caseID).Scan(&description); err != nil {
		return err
	}
	_, list, ok := strings.Cut(description, guidanceMarker)
	if !ok {
		return nil
	}
	list, _, _ = strings.Cut(list, "\n")
	var ids []string
	for _, id := range strings.Split(list, ",") {
		// Instruction IDs come from newID: exactly 32 lowercase hex digits.
		if id = strings.TrimSpace(id); len(id) == 32 && strings.Trim(id, "0123456789abcdef") == "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE operator_instructions SET state='applied',applied_at=now()
WHERE company_id=$1 AND state='pending' AND id=ANY($2)`, company, ids)
	return err
}

// evolutionCloseAllowed reports whether a failed close may discard the case.
// A candidate that already passed verification must survive a worker fault so
// it can still reach review instead of being cancelled with the mission.
func evolutionCloseAllowed(caseStatus string, passed bool) bool {
	return !((caseStatus == "candidate" || caseStatus == "approved") && passed)
}

// evolutionCloseAllowedFor extends evolutionCloseAllowed with the close reason.
// A supervisor that rejects the very same candidate twice (review_repeated)
// has explicitly discarded it, so the passed-candidate guard must not keep the
// case and mission alive: nothing would ever re-dispatch the review.
func evolutionCloseAllowedFor(caseStatus string, passed bool, reason string) bool {
	if reason == "review_repeated" {
		return true
	}
	return evolutionCloseAllowed(caseStatus, passed)
}

func closeEvolutionWork(ctx context.Context, tx pgx.Tx, s Scope, caseID, mission, status, summary string) error {
	return closeEvolutionWorkFor(ctx, tx, s, caseID, mission, status, summary, "")
}

func closeEvolutionWorkFor(ctx context.Context, tx pgx.Tx, s Scope, caseID, mission, status, summary, reason string) error {
	if status == "failed" {
		var caseStatus string
		var passed bool
		err := tx.QueryRow(ctx, `SELECT status,passed FROM maintenance_cases WHERE company_id=$1 AND id=$2 AND is_evolution`, s.company, caseID).Scan(&caseStatus, &passed)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && !evolutionCloseAllowedFor(caseStatus, passed, reason) {
			return appendEvent(ctx, tx, s, "maintenance.evolution.close_skipped", Receipt{ID: caseID, Status: caseStatus})
		}
	}
	missionState, taskState, event := "cancelled", "cancelled", "mission.cancel"
	if status == "no_change" {
		missionState, taskState, event = "succeeded", "completed", "mission.succeeded"
	}
	_, err := tx.Exec(ctx, `UPDATE maintenance_cases SET status=$3,inspection_summary=$4,passed=CASE WHEN $5 THEN false ELSE passed END,updated_at=now() WHERE company_id=$1 AND id=$2 AND is_evolution`, s.company, caseID, status, summary, reason == "review_repeated")
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE missions SET state=$3 WHERE company_id=$1 AND id=$2`, s.company, mission, missionState); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE tasks SET state=$3 WHERE company_id=$1 AND mission_id=$2 AND state NOT IN ('completed','cancelled')`, s.company, mission, taskState); err != nil {
		return err
	}
	rememberEvolutionOutcome(ctx, tx, s.company, caseID, status, summary)
	return appendEvent(ctx, tx, s, event, Receipt{ID: mission, Status: missionState})
}

// rememberEvolutionOutcome appends the round result to the assigned employee's
// MEMORY.md so the next round knows how the previous one ended. It is best
// effort: a memory failure never changes the outcome of the round.
func rememberEvolutionOutcome(ctx context.Context, tx pgx.Tx, company, caseID, status, summary string) {
	store := NewEmployeeMemoryStoreFromBlobRoot(os.Getenv("POLIS_BLOB_ROOT"))
	if store == nil {
		return
	}
	var title, employee string
	if err := tx.QueryRow(ctx, `SELECT left(title,80),COALESCE(employee_id,'') FROM maintenance_cases WHERE company_id=$1 AND id=$2`, company, caseID).Scan(&title, &employee); err != nil || employee == "" {
		return
	}
	_ = store.AppendAuto(company, employee, evolutionMemoryEntry(title, status, summary))
}

func evolutionMemoryEntry(title, status, summary string) string {
	reason := []rune(strings.Join(strings.Fields(summary), " "))
	if len(reason) > 300 {
		reason = append(reason[:300], '…')
	}
	return title + " · " + status + " · " + string(reason)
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
