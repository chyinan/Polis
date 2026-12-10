package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/taskvalidation"
	"strings"
)

func readWorkerMission(ctx context.Context, tx pgx.Tx, s Scope, t Task, product bool) (string, []byte, error) {
	if t.FlowPhase == "awaiting_plan" {
		return "", nil, core.Denied
	}
	if product && specialist(t.FlowPhase) {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks h JOIN tasks p ON p.company_id=h.company_id AND p.id=h.flow_parent AND p.generation=h.flow_generation AND p.state='candidate'
 JOIN employees e ON e.company_id=h.company_id AND e.id=h.owner AND e.enabled AND NOT e.standby
 WHERE h.company_id=$1 AND h.id=$2 AND h.owner<>p.owner AND e.role_name=CASE h.flow_phase WHEN 'impact' THEN 'frontend' ELSE 'review' END)`, s.company, t.ID).Scan(&ok)
		if err != nil {
			return "", nil, err
		}
		if !ok {
			return "", nil, core.Denied
		}
		return readDispatchableMission(ctx, tx, s, t.Mission, true, "")
	}
	if product && (t.FlowPhase == "plan" || t.FlowPhase == "review") {
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks h JOIN tasks p ON p.company_id=h.company_id AND p.id=h.flow_parent
 JOIN employees e ON e.company_id=p.company_id AND e.id=p.owner WHERE h.company_id=$1 AND h.id=$2 AND e.manager_id=h.owner)`, s.company, t.ID).Scan(&allowed)
		if err != nil {
			return "", nil, err
		}
		if !allowed {
			return "", nil, core.Denied
		}
		return readDispatchableMission(ctx, tx, s, t.Mission, true, "")
	}
	return readDispatchableMission(ctx, tx, s, t.Mission, product, t.Owner)
}

func (k *Kernel) insertHandoff(ctx context.Context, tx pgx.Tx, s Scope, parent Task, owner, phase, note string, contract taskvalidation.AcceptanceContract) error {
	id := newID()
	tag, err := tx.Exec(ctx, `INSERT INTO tasks(company_id,id,mission_id,owner,kind,flow_parent,flow_generation,flow_phase,flow_note)
 VALUES($1,$2,$3,$4,'compat',$5,$6,$7,$8) ON CONFLICT DO NOTHING`, s.company, id, parent.Mission, owner, parent.ID, parent.Generation, phase, note)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	vb, err := taskvalidation.Bind(id, parent.Mission, &contract)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(vb.Contract)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO task_validation_bindings(company_id,task_id,mission_id,acceptance_revision,runner_kind,runner_revision,configuration_digest,contract) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, s.company, id, parent.Mission, vb.AcceptanceRevision, vb.RunnerKind, vb.RunnerRevision, vb.ConfigurationDigest, raw)
	if err != nil {
		return err
	}
	digest, err := putBlob(k.root, s.company, []byte("Pending assignment."))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO worker_workspaces(company_id,task_id,digest) VALUES($1,$2,$3)", s.company, id, digest)
	if err != nil {
		return err
	}
	return appendEvent(ctx, tx, s, "task.handoff."+phase, map[string]string{"id": id, "source_task": parent.ID, "employee": owner})
}

const latestManagerFeedbackLabel = "Latest manager feedback: "

// withoutLatestManagerFeedback drops the feedback paragraph appended by an
// earlier maintenance revise so a new return replaces it instead of stacking.
func withoutLatestManagerFeedback(note string) string {
	if strings.HasPrefix(note, latestManagerFeedbackLabel) {
		return ""
	}
	if i := strings.Index(note, "\n\n"+latestManagerFeedbackLabel); i >= 0 {
		return note[:i]
	}
	return note
}

// managerRevisionNote keeps the assigned work order and replaces any earlier
// manager feedback with the latest instructions.
func managerRevisionNote(workOrder, instructions string) string {
	note := latestManagerFeedbackLabel + instructions
	if workOrder = withoutLatestManagerFeedback(workOrder); workOrder != "" {
		note = workOrder + "\n\n" + note
	}
	return note
}

func supervisorContract() taskvalidation.AcceptanceContract {
	return taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{"decision", "instructions"}}
}

func (k *Kernel) prepareManagerPlan(ctx context.Context, tx pgx.Tx, s Scope, mission, id, owner, goal string) error {
	var manager string
	err := tx.QueryRow(ctx, `SELECT m.id FROM employees e JOIN employees m ON m.company_id=e.company_id AND m.id=e.manager_id AND m.enabled WHERE e.company_id=$1 AND e.id=$2`, s.company, owner).Scan(&manager)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var description string
	if err = tx.QueryRow(ctx, "SELECT COALESCE((SELECT description FROM maintenance_cases WHERE company_id=$1 AND mission_id=$2),'')", s.company, mission).Scan(&description); err != nil {
		return err
	}
	if description != "" {
		goal += "\n" + description
	}
	var generation int64
	err = tx.QueryRow(ctx, "UPDATE tasks SET flow_phase='awaiting_plan' WHERE company_id=$1 AND id=$2 RETURNING generation", s.company, id).Scan(&generation)
	if err != nil {
		return err
	}
	return k.insertHandoff(ctx, tx, s, Task{ID: id, Mission: mission, Generation: generation}, manager, "plan", "Prepare a work order and acceptance criteria for "+owner+". Mission: "+goal, supervisorContract())
}

type ReportingAssignment struct {
	Company string
	Task    Task
}

func (k *Kernel) ReportingAssignments(ctx context.Context) ([]ReportingAssignment, error) {
	if err := k.refreshReportingLines(ctx); err != nil {
		return nil, err
	}
	rows, err := k.pool.Query(ctx, `SELECT t.company_id,t.id FROM tasks t JOIN missions m ON m.company_id=t.company_id AND m.id=t.mission_id AND m.state='active'
 JOIN employees e ON e.company_id=t.company_id AND e.id=t.owner AND e.enabled
WHERE t.kind='compat' AND NOT EXISTS (
 SELECT 1 FROM maintenance_cases c JOIN companies co ON co.id=c.company_id
 WHERE c.company_id=t.company_id AND c.mission_id=t.mission_id
 AND (NOT co.self_evolution OR co.state<>'active' OR (c.is_evolution AND NOT co.evolution_enabled))
) AND ((t.state='ready' AND (NOT e.standby OR t.flow_phase IN ('plan','review')) AND t.flow_phase IN ('plan','review','assigned','revision','impact','acceptance')
 AND (t.flow_phase<>'review' OR NOT EXISTS(SELECT 1 FROM tasks z WHERE z.company_id=t.company_id AND z.flow_parent=t.flow_parent AND z.flow_generation=t.flow_generation AND z.flow_phase IN ('impact','acceptance') AND z.state<>'completed')))
 OR (t.state='candidate' AND t.flow_phase NOT IN ('plan','review') AND e.manager_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM tasks h WHERE h.company_id=t.company_id AND h.flow_parent=t.id AND h.flow_generation=t.generation AND h.flow_phase='review')))
 ORDER BY t.company_id,t.id`)
	if err != nil {
		return nil, err
	}
	var ids [][2]string
	for rows.Next() {
		var pair [2]string
		if err = rows.Scan(&pair[0], &pair[1]); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, pair)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	var out []ReportingAssignment
	for _, pair := range ids {
		s := Scope{pair[0]}
		t, err := k.taskByID(ctx, s, pair[1])
		if err != nil {
			return nil, err
		}
		if t.State == "candidate" {
			err = k.enqueueManagerReview(ctx, s, t)
			if err != nil && !errors.Is(err, core.Conflict) {
				return nil, err
			}
			continue
		}
		out = append(out, ReportingAssignment{s.company, t})
	}
	return out, nil
}

// A roster change can move an assignment while its former manager is offline.
// Reassign only after that manager's old session has been fenced and stopped.
func (k *Kernel) refreshReportingLines(ctx context.Context) error {
	const links = ` FROM tasks h JOIN tasks p ON p.company_id=h.company_id AND p.id=h.flow_parent
 JOIN employees e ON e.company_id=p.company_id AND e.id=p.owner
 JOIN missions m ON m.company_id=h.company_id AND m.id=h.mission_id
 WHERE h.flow_phase IN ('plan','review') AND h.state IN ('ready','working','blocked') AND m.state='active'
 AND e.manager_id IS DISTINCT FROM h.owner
 AND NOT EXISTS(SELECT 1 FROM worker_sessions s WHERE s.company_id=h.company_id AND s.task_id=h.id AND s.state<>'stopped')`
	rows, err := k.pool.Query(ctx, "SELECT h.company_id,h.id"+links)
	if err != nil {
		return err
	}
	var items [][2]string
	for rows.Next() {
		var p [2]string
		if err = rows.Scan(&p[0], &p[1]); err != nil {
			rows.Close()
			return err
		}
		items = append(items, p)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, item := range items {
		_, err = k.TXWrite(ctx, Scope{item[0]}, nil, newID(), "task.handoff.reroute", item[1], func(tx pgx.Tx) (Receipt, error) {
			var manager, parent, phase string
			e := tx.QueryRow(ctx, "SELECT COALESCE(e.manager_id,''),p.id,h.flow_phase"+links+" AND h.company_id=$1 AND h.id=$2 FOR UPDATE OF h,p", item[0], item[1]).Scan(&manager, &parent, &phase)
			if errors.Is(e, pgx.ErrNoRows) {
				return Receipt{ID: item[1], Status: "settled"}, nil
			}
			if e != nil {
				return Receipt{}, e
			}
			if manager != "" {
				_, e = tx.Exec(ctx, "UPDATE tasks SET owner=$3,state='ready',generation=generation+1 WHERE company_id=$1 AND id=$2", item[0], item[1], manager)
			} else {
				_, e = tx.Exec(ctx, "UPDATE tasks SET state='cancelled' WHERE company_id=$1 AND id=$2", item[0], item[1])
				if e == nil && phase == "plan" {
					_, e = tx.Exec(ctx, "UPDATE tasks SET flow_phase='assigned' WHERE company_id=$1 AND id=$2", item[0], parent)
				}
			}
			return Receipt{ID: item[1], Status: "rerouted"}, e
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (k *Kernel) enqueueManagerReview(ctx context.Context, s Scope, t Task) error {
	_, err := k.TXWrite(ctx, s, nil, fmt.Sprintf("handoff-%s-%d", t.ID, t.Generation), "task.review.assign", t.ID, func(tx pgx.Tx) (Receipt, error) {
		var manager, goal, digest string
		err := tx.QueryRow(ctx, `SELECT boss.id,m.goal,w.digest FROM tasks t JOIN employees e ON e.company_id=t.company_id AND e.id=t.owner JOIN employees boss ON boss.company_id=e.company_id AND boss.id=e.manager_id AND boss.enabled
 JOIN missions m ON m.company_id=t.company_id AND m.id=t.mission_id AND m.state='active' JOIN worker_workspaces w ON w.company_id=t.company_id AND w.task_id=t.id
 WHERE t.company_id=$1 AND t.id=$2 AND t.state='candidate' AND t.generation=$3 FOR UPDATE OF t`, s.company, t.ID, t.Generation).Scan(&manager, &goal, &digest)
		if errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, core.Conflict
		}
		if err != nil {
			return Receipt{}, err
		}
		content, err := readBlob(k.root, s.company, digest)
		if err != nil {
			return Receipt{}, err
		}
		note := "Review " + t.Owner + "'s deliverable. Mission: " + goal + "\nWork order: " + t.FlowNote + "\nSubmission:\n" + string(content)
		var description, commit string
		err = tx.QueryRow(ctx, "SELECT description,candidate_commit FROM maintenance_cases WHERE company_id=$1 AND mission_id=$2 AND status='candidate'", s.company, t.Mission).Scan(&description, &commit)
		if err == nil {
			note = "Review " + t.Owner + "'s deliverable. Mission: " + goal + "\n" + description + "\nWork order: " + t.FlowNote + "\nCandidate " + commit
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, err
		}
		err = k.insertHandoff(ctx, tx, s, t, manager, "review", note, supervisorContract())
		if err == nil {
			var reviewID string
			err = tx.QueryRow(ctx, "SELECT id FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase='review'", s.company, t.ID, t.Generation).Scan(&reviewID)
			if err == nil {
				body := "已提交任务成果，交请审核。"
				if commit != "" {
					body = "源码验证通过，提交候选 " + commit + "。"
				}
				err = handoffMessage(ctx, tx, s, t.Mission, reviewID, t.Owner, manager, body)
			}
		}
		if err == nil {
			err = k.assignSpecialists(ctx, tx, s, t, manager, note)
		}
		return Receipt{ID: t.ID, Status: "in_review"}, err
	})
	return err
}

func (k *Kernel) handleManagerSubmission(ctx context.Context, tx pgx.Tx, s Scope, t Task, content []byte) error {
	if !specialist(t.FlowPhase) && t.FlowPhase != "plan" && t.FlowPhase != "review" {
		return nil
	}
	var choice *struct {
		Decision     string
		Instructions string
	}
	if json.Unmarshal(content, &choice) != nil || choice == nil {
		return peerToolError{Code: core.Malformed, Rejection: productDeliveryFailureRejection(
			"invalid_supervisor_decision", "Write a JSON decision object in the workspace and run workspace_check again before submitting.",
			"workspace", "JSON decision object", "invalid_decision_object",
		)}
	}
	if strings.TrimSpace(choice.Instructions) == "" {
		return peerToolError{Code: core.Malformed, Rejection: productDeliveryFailureRejection(
			"missing_supervisor_instructions", "Fill in non-blank instructions in the workspace and run workspace_check again before submitting.",
			"instructions", "non-blank instructions", "missing_or_blank_instructions",
		)}
	}
	var parentID string
	var generation int64
	err := tx.QueryRow(ctx, "SELECT flow_parent,flow_generation FROM tasks WHERE company_id=$1 AND id=$2", s.company, t.ID).Scan(&parentID, &generation)
	if err != nil {
		return err
	}
	parent, err := taskRow(ctx, tx, s, parentID)
	if err != nil {
		return err
	}
	var manager string
	if err = tx.QueryRow(ctx, "SELECT COALESCE(manager_id,'') FROM employees WHERE company_id=$1 AND id=$2 FOR SHARE", s.company, parent.Owner).Scan(&manager); err != nil {
		return err
	}
	if specialist(t.FlowPhase) {
		if parent.Generation != generation || parent.State != "candidate" || manager == t.Owner || (choice.Decision != "approve" && choice.Decision != "revise") {
			return core.Denied
		}
		if _, _, err := readWorkerMission(ctx, tx, s, t, true); err != nil {
			return err
		}
		return k.submitSpecialist(ctx, tx, s, t, parent, manager, choice.Decision, choice.Instructions)
	}
	if manager != t.Owner || parent.Generation != generation {
		return core.Conflict
	}
	if err = handoffMessage(ctx, tx, s, parent.Mission, parent.ID, t.Owner, parent.Owner, choice.Instructions); err != nil {
		return err
	}
	decisionEvent := map[string]string{"id": t.ID, "source_task": parentID, "manager": t.Owner, "employee": parent.Owner, "instructions": choice.Instructions}
	if t.FlowPhase == "plan" {
		if choice.Decision != "plan" || parent.FlowPhase != "awaiting_plan" {
			return core.Malformed
		}
		_, err = tx.Exec(ctx, "UPDATE tasks SET flow_phase='assigned',flow_note=$3 WHERE company_id=$1 AND id=$2", s.company, parentID, choice.Instructions)
	} else {
		if parent.State != "candidate" {
			return core.Conflict
		}
		var caseID, commit, patch string
		var eligible bool
		lookup := tx.QueryRow(ctx, `SELECT c.id, c.status='candidate' AND c.passed AND c.employee_id=$3 AND co.self_evolution AND co.state='active',
 c.candidate_commit,CASE WHEN c.is_evolution THEN c.diff ELSE '' END
 FROM maintenance_cases c JOIN companies co ON co.id=c.company_id WHERE c.company_id=$1 AND c.mission_id=$2 FOR UPDATE OF c`, s.company, t.Mission, parent.Owner).Scan(&caseID, &eligible, &commit, &patch)
		if lookup != nil && !errors.Is(lookup, pgx.ErrNoRows) {
			return lookup
		}
		if lookup == nil && !eligible {
			return core.Conflict
		}
		switch choice.Decision {
		case "approve":
			var blocked bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_generation=$3 AND flow_phase IN ('impact','acceptance') AND (state<>'completed' OR plan->>'decision' IS DISTINCT FROM 'approve'))`, s.company, parent.ID, generation).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return productDeliveryDenied("specialist_approval_required", "Review the specialist conclusions. Wait for any pending reviews. If a specialist requests revise, set decision to revise, write concrete changes in instructions, run workspace_check again, and submit with task_submit.", "decision", "completed specialist approvals", "specialist_approval_missing")
			}
			if err := requirePatchDelivery(ctx, tx, s, t, commit, patch); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "UPDATE tasks SET state='completed' WHERE company_id=$1 AND id=$2", s.company, parentID)
			if err == nil && caseID != "" {
				_, err = tx.Exec(ctx, `UPDATE maintenance_cases SET status='approved',reviewed_commit=candidate_commit,
inspection_summary=CASE WHEN is_evolution THEN $3 ELSE inspection_summary END, updated_at=now()
WHERE company_id=$1 AND id=$2`, s.company, caseID, choice.Instructions)
				if err == nil {
					_, err = tx.Exec(ctx, "UPDATE missions SET state='succeeded' WHERE company_id=$1 AND id=$2", s.company, t.Mission)
					if err == nil {
						err = appendEvent(ctx, tx, s, "mission.succeeded", Receipt{ID: t.Mission, Status: "succeeded"})
					}
				}
			}
		case "revise":
			if caseID != "" {
				// Only unattended cases include the patch here. Re-verification is
				// valid, but a second identical return cannot make progress.
				if patch != "" {
					digest := fingerprint(patch)
					decisionEvent["returned_commit"] = commit
					decisionEvent["returned_patch"] = digest
					var repeated bool
					if err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT payload->>'returned_commit'=$3 OR payload->>'returned_patch'=$4
FROM events WHERE company_id=$1 AND kind='task.handoff.revise' AND payload->>'source_task'=$2 ORDER BY company_seq DESC LIMIT 1),false)`,
						s.company, parentID, commit, digest).Scan(&repeated); err != nil {
						return err
					}
					if repeated {
						if err = closeEvolutionWorkFor(ctx, tx, s, caseID, t.Mission, "failed", choice.Instructions, "review_repeated"); err != nil {
							return err
						}
						err = evolutionCooldown(ctx, tx, s.company, "review_repeated")
						break
					}
				}
				_, err = tx.Exec(ctx, "UPDATE maintenance_cases SET status='verification_failed',passed=false,reviewed_commit='',updated_at=now() WHERE company_id=$1 AND id=$2", s.company, caseID)
				if err == nil {
					_, err = tx.Exec(ctx, "UPDATE tasks SET state='ready',flow_phase='assigned',generation=generation+1,flow_note=$3 WHERE company_id=$1 AND id=$2", s.company, parentID, managerRevisionNote(parent.FlowNote, choice.Instructions))
				}
			} else {
				_, err = tx.Exec(ctx, "UPDATE tasks SET state='completed' WHERE company_id=$1 AND id=$2", s.company, parentID)
				if err == nil {
					var contract taskvalidation.AcceptanceContract
					var raw []byte
					if err = tx.QueryRow(ctx, "SELECT acceptance_contract FROM missions WHERE company_id=$1 AND id=$2", s.company, t.Mission).Scan(&raw); err != nil {
						return err
					}
					if err = json.Unmarshal(raw, &contract); err != nil {
						return err
					}
					err = k.insertHandoff(ctx, tx, s, t, parent.Owner, "revision", managerRevisionNote(parent.FlowNote, choice.Instructions), contract)
				}
			}
		default:
			return peerToolError{Code: core.Malformed, Rejection: productDeliveryFailureRejection(
				"invalid_review_decision", "Set decision to approve or revise in the workspace, run workspace_check again, and submit with task_submit.",
				"decision", "approve or revise", "unsupported_decision",
			)}
		}
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE tasks SET state='completed' WHERE company_id=$1 AND id=$2", s.company, t.ID)
	if err == nil {
		err = appendEvent(ctx, tx, s, "task.handoff."+choice.Decision, decisionEvent)
	}
	if err == nil && t.FlowPhase == "review" && choice.Decision == "approve" {
		tag, e := tx.Exec(ctx, `UPDATE missions m SET state='succeeded' WHERE m.company_id=$1 AND m.id=$2 AND m.state='active'
AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.company_id=m.company_id AND t.mission_id=m.id AND t.kind='compat' AND t.state NOT IN ('completed','cancelled'))`, s.company, t.Mission)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 1 {
			return appendEvent(ctx, tx, s, "mission.succeeded", Receipt{ID: t.Mission, Status: "succeeded"})
		}
	}
	return err
}
