// pattern: Imperative Shell
package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/fixture"
	"polis/internal/runner"
)

func (k *Kernel) TXCreateProbe(ctx context.Context, s Scope, mission string) (Task, error) {
	if !core.ValidID(mission) {
		return Task{}, core.Malformed
	}
	digest, e := putBlob(k.root, s.company, []byte(fixture.Source))
	if e != nil {
		return Task{}, e
	}
	r, e := k.TXWrite(ctx, s, nil, "probe-"+mission, "probe.create", mission, func(tx pgx.Tx) (Receipt, error) {
		var occupied bool
		e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))", s.company).Scan(&occupied)
		if e != nil {
			return Receipt{}, e
		}
		if occupied {
			return Receipt{}, core.Conflict
		}
		id, bootstrap, message := newID(), newID(), newID()
		_, e = tx.Exec(ctx, "INSERT INTO missions(company_id,id,state,activation_id,contract) VALUES($1,$2,'active',$3,$4)", s.company, mission, newID(), fixture.Revision)
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO tasks(company_id,id,mission_id,owner,kind,state,plan) VALUES($1,$2,$3,'emp-planning','bootstrap_plan','completed',$4)", s.company, bootstrap, mission, []byte(`{"template":"signed-zero@1","owner":"emp-backend","checker":"emp-review","milestones":["signed-number","optional-unit"],"dependencies":[],"assumptions":["disposable fixture"],"ambiguities":[]}`))
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO tasks(company_id,id,mission_id,owner,kind) VALUES($1,$2,$3,'emp-backend','compat')", s.company, id, mission)
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO messages(company_id,id,mission_id,task_id,sender,recipient,kind,body) VALUES($1,$2,$3,$4,'emp-planning','emp-backend','request','preserve signed-zero compatibility and implement the authorized formatting milestones')", s.company, message, mission, id)
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO obligations(company_id,id,task_id,owner) VALUES($1,$2,$3,'emp-backend')", s.company, message, id)
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO worker_workspaces(company_id,task_id,digest) VALUES($1,$2,$3)", s.company, id, digest)
		return Receipt{ID: id, Status: "ready"}, e
	})
	if e != nil {
		return Task{}, e
	}
	tx, e := k.pool.Begin(ctx)
	if e != nil {
		return Task{}, e
	}
	defer tx.Rollback(ctx)
	return taskRow(ctx, tx, s, r.ID)
}

func (k *Kernel) TXNewWorker(ctx context.Context, s Scope, task, profile string) (Binding, error) {
	return k.TXNewWorkerWithToolBudget(ctx, s, task, profile, 0)
}

func (k *Kernel) TXNewWorkerWithToolBudget(ctx context.Context, s Scope, task, profile string, toolCallLimit int64) (Binding, error) {
	return k.txNewWorkerWithToolBudget(ctx, s, task, profile, toolCallLimit, false)
}

// TXNewProductProviderWorkerWithToolBudget creates a WorkerSession only for
// the assigned product task in the active mission. It also
// fences a second provider attempt for a Task that already has a session.
func (k *Kernel) TXNewProductProviderWorkerWithToolBudget(ctx context.Context, s Scope, task, profile string, toolCallLimit int64) (Binding, error) {
	return k.txNewWorkerWithToolBudget(ctx, s, task, profile, toolCallLimit, true)
}

// ValidateProductProviderAuthorizationBinding rereads the persisted product
// Task, immutable validator binding, workspace CAS and restoring session in a
// single read snapshot immediately before provider reservation.
func (k *Kernel) ValidateProductProviderAuthorizationBinding(ctx context.Context, b Binding, profile string, toolCallLimit int64) error {
	if b.session == "" || profile == "" || toolCallLimit < 0 {
		return core.Malformed
	}
	tx, err := k.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var incarnation string
	if err = tx.QueryRow(ctx, "SELECT incarnation FROM runtime_control WHERE singleton").Scan(&incarnation); err != nil {
		return err
	}
	if incarnation != k.incarnation || b.incarnation != incarnation {
		return core.StaleEpoch
	}
	var state, employee, taskID, sessionIncarnation, sessionProfile string
	var sessionEpoch, employeeEpoch, sessionToolCallLimit int64
	err = tx.QueryRow(ctx, `SELECT s.state,s.employee_id,s.task_id,s.epoch,s.incarnation,s.profile,s.tool_call_limit,e.epoch
FROM worker_sessions s JOIN employees e ON e.company_id=s.company_id AND e.id=s.employee_id
WHERE s.company_id=$1 AND s.id=$2`, b.scope.company, b.session).Scan(
		&state, &employee, &taskID, &sessionEpoch, &sessionIncarnation, &sessionProfile, &sessionToolCallLimit, &employeeEpoch,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.OutOfScope
	}
	if err != nil {
		return err
	}
	if employee != b.employee || taskID != b.task || sessionEpoch != b.epoch || employeeEpoch != b.epoch || sessionIncarnation != b.incarnation {
		return core.StaleEpoch
	}
	if state != "restoring" || sessionProfile != profile || sessionToolCallLimit != toolCallLimit {
		return core.Conflict
	}
	task, err := taskRow(ctx, tx, b.scope, b.task)
	if err != nil {
		return err
	}
	if task.Mission == "" || task.State != "ready" || task.Owner != b.employee || !task.IsProductProviderExecutable() ||
		!task.HasValidProductValidationBinding() || task.ValidationBinding.ConfigurationDigest != b.taskValidationBindingDigest {
		return core.Conflict
	}
	mission, _, err := readWorkerMission(ctx, tx, b.scope, task, true)
	if err != nil {
		return err
	}
	if mission != "active" {
		return core.Conflict
	}
	var workspaceDigest string
	var workspaceRevision int64
	err = tx.QueryRow(ctx, "SELECT digest,revision FROM worker_workspaces WHERE company_id=$1 AND task_id=$2", b.scope.company, task.ID).Scan(&workspaceDigest, &workspaceRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Conflict
	}
	if err != nil {
		return err
	}
	if !IsValidProductWorkspaceCAS(workspaceDigest, workspaceRevision) || workspaceDigest != b.workspaceDigest || workspaceRevision != b.workspaceRevision {
		return core.Conflict
	}
	return tx.Commit(ctx)
}

func (k *Kernel) txNewWorkerWithToolBudget(ctx context.Context, s Scope, task, profile string, toolCallLimit int64, productProvider bool) (Binding, error) {
	var b Binding
	if toolCallLimit < 0 {
		return b, core.Malformed
	}
	r, e := k.TXWrite(ctx, s, nil, newID(), "worker.restore", []string{task, profile}, func(tx pgx.Tx) (Receipt, error) {
		var productWorkspaceDigest, productValidationBindingDigest string
		var productWorkspaceRevision int64
		t, e := taskRow(ctx, tx, s, task)
		if e != nil {
			return Receipt{}, e
		}
		if productProvider {
			if !t.IsProductProviderExecutable() || t.State != "ready" {
				return Receipt{}, core.Denied
			}
			var occupiedTask bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM worker_sessions WHERE company_id=$1 AND task_id=$2 AND state<>'stopped')", s.company, t.ID).Scan(&occupiedTask); err != nil {
				return Receipt{}, err
			}
			if occupiedTask {
				return Receipt{}, core.Denied
			}
			if !t.HasValidProductValidationBinding() {
				return Receipt{}, core.Denied
			}
			if e = tx.QueryRow(ctx, "SELECT digest,revision FROM worker_workspaces WHERE company_id=$1 AND task_id=$2", s.company, t.ID).Scan(&productWorkspaceDigest, &productWorkspaceRevision); e != nil {
				return Receipt{}, e
			}
			if !IsValidProductWorkspaceCAS(productWorkspaceDigest, productWorkspaceRevision) {
				return Receipt{}, core.Integrity
			}
			productValidationBindingDigest = t.ValidationBinding.ConfigurationDigest
		} else if (t.Kind != core.TaskKindBootstrapPlan && t.Kind != core.TaskKindCompat && t.Kind != core.TaskKindReview && t.Kind != core.TaskKindPeerBackend && t.Kind != core.TaskKindPeerFrontend && t.Kind != core.TaskKindPeerReview) || t.State == "completed" {
			return Receipt{}, core.Denied
		}
		ms, _, e := readWorkerMission(ctx, tx, s, t, productProvider)
		if e != nil {
			return Receipt{}, e
		}
		if ms != "active" {
			return Receipt{}, core.Denied
		}
		var occupied bool
		e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM worker_sessions WHERE company_id=$1 AND employee_id=$2 AND state!='stopped')", s.company, t.Owner).Scan(&occupied)
		if e != nil {
			return Receipt{}, e
		}
		if occupied {
			return Receipt{}, core.Denied
		}
		b = Binding{scope: s, task: t.ID, employee: t.Owner, incarnation: k.incarnation, session: newID(), workspaceDigest: productWorkspaceDigest, workspaceRevision: productWorkspaceRevision, taskValidationBindingDigest: productValidationBindingDigest}
		requireParticipation := productProvider && t.FlowPhase != "plan" && t.FlowPhase != "review"
		e = tx.QueryRow(ctx, "UPDATE employees SET epoch=epoch+1 WHERE company_id=$1 AND id=$2 AND enabled AND (NOT $3 OR NOT standby) RETURNING epoch", s.company, t.Owner, requireParticipation).Scan(&b.epoch)
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO worker_sessions(company_id,id,employee_id,task_id,generation,epoch,incarnation,profile,state,tool_call_limit) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'restoring',$9)", s.company, b.session, b.employee, task, t.Generation+1, b.epoch, b.incarnation, profile, toolCallLimit)
		return Receipt{ID: b.session, Status: "restoring"}, e
	})
	_ = r
	return b, e
}

func (k *Kernel) WorkerToolCallBudget(ctx context.Context, b Binding) (ToolCallBudget, error) {
	var budget ToolCallBudget
	e := k.pool.QueryRow(ctx, "SELECT tool_call_limit,tool_calls_used FROM worker_sessions WHERE company_id=$1 AND id=$2", b.scope.company, b.session).Scan(&budget.Limit, &budget.Used)
	if e != nil {
		return budget, e
	}
	budget.Remaining = -1
	if budget.Limit > 0 {
		budget.Remaining = budget.Limit - budget.Used
	}
	return budget, nil
}

func (k *Kernel) TXConsumeToolCall(ctx context.Context, b Binding, key, name string) (ToolCallBudget, error) {
	var budget ToolCallBudget
	_, e := k.TXWrite(ctx, b.scope, &b, key, "worker.tool_call", name, func(tx pgx.Tx) (Receipt, error) {
		if e := tx.QueryRow(ctx, "SELECT tool_call_limit,tool_calls_used FROM worker_sessions WHERE company_id=$1 AND id=$2 FOR UPDATE", b.scope.company, b.session).Scan(&budget.Limit, &budget.Used); e != nil {
			return Receipt{}, e
		}
		budget.Remaining = -1
		if budget.Limit > 0 {
			budget.Remaining = budget.Limit - budget.Used
			if budget.Remaining <= 0 {
				return Receipt{}, core.ToolCallBudgetExceeded
			}
		}
		budget.Used++
		if budget.Limit > 0 {
			budget.Remaining = budget.Limit - budget.Used
		}
		if _, e := tx.Exec(ctx, "UPDATE worker_sessions SET tool_calls_used=$3,recent_tools=array_append(recent_tools[GREATEST(1,cardinality(recent_tools)-10):],$4) WHERE company_id=$1 AND id=$2", b.scope.company, b.session, budget.Used, name); e != nil {
			return Receipt{}, e
		}
		return Receipt{ID: b.session, Status: "tool_call", Tool: name, Employee: b.employee}, nil
	})
	if e == nil && budget.Limit == 0 && budget.Used == 0 {
		budget, e = k.WorkerToolCallBudget(ctx, b)
	}
	return budget, e
}

func (k *Kernel) checkSession(ctx context.Context, tx pgx.Tx, b Binding, write bool) (string, error) {
	if b.session == "" || b.incarnation != k.incarnation {
		return "", core.StaleEpoch
	}
	var state, employee, incarnation, mission, taskID string
	var epoch, current int64
	var enabled bool
	e := tx.QueryRow(ctx, `SELECT s.state,s.employee_id,s.task_id,s.epoch,s.incarnation,e.epoch,m.state,e.enabled FROM worker_sessions s JOIN employees e ON e.company_id=s.company_id AND e.id=s.employee_id JOIN tasks t ON t.company_id=s.company_id AND t.id=s.task_id JOIN missions m ON m.company_id=t.company_id AND m.id=t.mission_id WHERE s.company_id=$1 AND s.id=$2`, b.scope.company, b.session).Scan(&state, &employee, &taskID, &epoch, &incarnation, &current, &mission, &enabled)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", core.OutOfScope
	}
	if e != nil {
		return "", e
	}
	if employee != b.employee || (b.task != "" && taskID != b.task) || epoch != b.epoch || current != b.epoch || incarnation != b.incarnation {
		return state, core.StaleEpoch
	}
	if write && (!enabled || state != "active" || mission != "active") {
		return state, core.Denied
	}
	if !write && state != "restoring" && state != "validating" && state != "activation_pending_environment" && state != "active" && state != "stopping" {
		return state, core.Denied
	}
	return state, nil
}

func (k *Kernel) workerTransition(ctx context.Context, b Binding, from, to, capability string) error {
	_, e := k.TXWrite(ctx, b.scope, nil, newID(), "worker."+to, b.session, func(tx pgx.Tx) (Receipt, error) {
		state, e := k.checkSession(ctx, tx, b, false)
		if e != nil {
			return Receipt{}, e
		}
		if state != from {
			return Receipt{}, core.Denied
		}
		if to == "active" || to == "activation_pending_environment" {
			var mission string
			e = tx.QueryRow(ctx, "SELECT m.state FROM worker_sessions s JOIN tasks t ON t.company_id=s.company_id AND t.id=s.task_id JOIN missions m ON m.company_id=t.company_id AND m.id=t.mission_id WHERE s.company_id=$1 AND s.id=$2", b.scope.company, b.session).Scan(&mission)
			if e != nil {
				return Receipt{}, e
			}
			if mission != "active" {
				return Receipt{}, core.Denied
			}
		}
		_, e = tx.Exec(ctx, "UPDATE worker_sessions SET state=$3,capability_digest=COALESCE(NULLIF($4,''),capability_digest) WHERE company_id=$1 AND id=$2", b.scope.company, b.session, to, capability)
		if e != nil {
			return Receipt{}, e
		}
		if to == "active" {
			_, e = tx.Exec(ctx, "UPDATE tasks t SET state='working',generation=s.generation FROM worker_sessions s WHERE t.company_id=s.company_id AND t.id=s.task_id AND s.company_id=$1 AND s.id=$2", b.scope.company, b.session)
		}
		return Receipt{ID: b.session, Status: to}, e
	})
	return e
}
func (k *Kernel) TXValidateWorker(ctx context.Context, b Binding) error {
	return k.workerTransition(ctx, b, "restoring", "validating", "")
}
func (k *Kernel) TXActivateWorker(ctx context.Context, b Binding, capability string) error {
	if capability == "" {
		return core.Denied
	}
	var attached bool
	if e := k.pool.QueryRow(ctx, "SELECT process_pid IS NOT NULL FROM worker_sessions WHERE company_id=$1 AND id=$2", b.scope.company, b.session).Scan(&attached); e != nil {
		return e
	}
	if !attached {
		return core.Denied
	}
	if e := k.workerTransition(ctx, b, "validating", "activation_pending_environment", ""); e != nil {
		return e
	}
	// Native fixture is read-only; the only write capability is this mediated binding.
	return k.workerTransition(ctx, b, "activation_pending_environment", "active", capability)
}
func (k *Kernel) TXBeginStop(ctx context.Context, b Binding) error {
	_, e := k.TXWrite(ctx, b.scope, nil, newID(), "worker.stopping", b.session, func(tx pgx.Tx) (Receipt, error) {
		if _, e := k.checkSession(ctx, tx, b, false); e != nil {
			return Receipt{}, e
		}
		_, e := tx.Exec(ctx, "UPDATE worker_sessions SET state='stopping' WHERE company_id=$1 AND id=$2 AND state NOT IN ('stopped','reconcile_required')", b.scope.company, b.session)
		return Receipt{ID: b.session, Status: "stopping"}, e
	})
	return e
}

// TXFinalizeWorkerBeforeProcess records a terminal worker state when a
// provider process could not be started. No process proof exists in this
// branch, so it is deliberately separate from TXConfirmStopped.
func (k *Kernel) TXFinalizeWorkerBeforeProcess(ctx context.Context, b Binding, reason, key string) error {
	if reason == "" {
		return core.Malformed
	}
	_, e := k.TXWrite(ctx, b.scope, nil, key, "worker.failed", struct {
		Session string
		Reason  string
	}{b.session, reason}, func(tx pgx.Tx) (Receipt, error) {
		if _, e := k.checkSession(ctx, tx, b, false); e != nil {
			return Receipt{}, e
		}
		tag, e := tx.Exec(ctx, "UPDATE worker_sessions SET state='stopped',stop_receipt=$3 WHERE company_id=$1 AND id=$2 AND process_pid IS NULL AND state NOT IN ('stopped','reconcile_required')", b.scope.company, b.session, "provider-process-not-started:"+reason)
		if e != nil {
			return Receipt{}, e
		}
		if tag.RowsAffected() != 1 {
			return Receipt{}, core.Conflict
		}
		return Receipt{ID: b.session, Status: "stopped"}, nil
	})
	return e
}
const (
	noSubmitRetryMarker = "[auto-retry:no-submit]"
	noSubmitRetryNote   = "上次会话在未提交的情况下结束。本次不要等待同事回复；完成后先调用 workspace_check，PASS 后调用 task_submit 提交。"
	noSubmitRetryLimit  = 2
	// Provider-side failures (transport errors, early stop reasons) are not the
	// model forgetting to submit; they get their own, larger retry budget.
	providerRetryMarker = "[auto-retry:provider-failure]"
	providerRetryNote   = "上次会话因提供方运行错误中断（不是未提交）。请基于工作区现有进度继续，完成后先调用 workspace_check，PASS 后调用 task_submit 提交。"
	providerRetryLimit  = 10
)

func (k *Kernel) TXConfirmStopped(ctx context.Context, b Binding, proof runner.StopProof) error {
	if !proof.For(b.session) {
		return core.Denied
	}
	var terminalInbox peerInboxAddress
	defer func() {
		if terminalInbox != (peerInboxAddress{}) {
			k.peerWaiters.notify(terminalInbox)
		}
	}()
	_, e := k.TXWrite(ctx, b.scope, nil, newID(), "worker.stopped", b.session, func(tx pgx.Tx) (Receipt, error) {
		if _, e := k.checkSession(ctx, tx, b, false); e != nil {
			return Receipt{}, e
		}
		tag, e := tx.Exec(ctx, "UPDATE worker_sessions SET state='stopped',stop_receipt=$3 WHERE company_id=$1 AND id=$2 AND state='stopping' AND process_pid=$4", b.scope.company, b.session, proof.Description(), proof.PID())
		if e != nil {
			return Receipt{}, e
		}
		if tag.RowsAffected() != 1 {
			return Receipt{}, core.Denied
		}
		if b.taskValidationBindingDigest != "" {
			// A worker that stops without submitting (e.g. ended its turn after peer_send)
			// is re-dispatched up to noSubmitRetryLimit times before the task is blocked.
			// A session whose provider turn failed is counted separately.
			marker, note, limit := noSubmitRetryMarker, noSubmitRetryNote, noSubmitRetryLimit
			var providerFailed bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM worker_observations WHERE company_id=$1 AND session_id=$2
 AND reason='provider_terminal' AND data->>'state' IN ('failed','inconclusive') AND data->>'outcome'<>'cancelled')`, b.scope.company, b.session).Scan(&providerFailed); e != nil {
				return Receipt{}, e
			}
			var maintenanceEngineer bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM maintenance_cases c JOIN tasks t ON t.company_id=c.company_id AND t.mission_id=c.mission_id
 WHERE c.company_id=$1 AND t.id=$2 AND c.employee_id=$3 AND COALESCE(t.flow_phase,'') NOT IN ('plan','review'))`, b.scope.company, b.task, b.employee).Scan(&maintenanceEngineer); e != nil {
				return Receipt{}, e
			}
			marker, note, limit = noSubmitRetryPolicy(providerFailed, maintenanceEngineer)
			var flowNote string
			e = tx.QueryRow(ctx, "SELECT flow_note FROM tasks WHERE company_id=$1 AND id=$2 AND state='working' FOR UPDATE", b.scope.company, b.task).Scan(&flowNote)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return Receipt{}, e
			}
			if e == nil {
				nextState, nextNote := nextRetryState(flowNote, marker, note, limit)
				if nextState == "blocked" {
					// The delegator would otherwise wait forever for a child that can no longer submit.
					child, ce := taskRow(ctx, tx, b.scope, b.task)
					if ce != nil {
						return Receipt{}, ce
					}
					if terminalInbox, ce = k.notifyDelegatorTerminal(ctx, tx, b.scope, child, nextState); ce != nil {
						return Receipt{}, ce
					}
				}
				if _, e = tx.Exec(ctx, "UPDATE tasks SET state=$3,flow_note=$4 WHERE company_id=$1 AND id=$2 AND state='working'", b.scope.company, b.task, nextState, nextNote); e != nil {
					return Receipt{}, e
				}
			}
		}
		return Receipt{ID: b.session, Status: "stopped"}, nil
	})
	return e
}

func (k *Kernel) TXRecordProviderTerminal(ctx context.Context, b Binding, state, outcome string, usage any, key string) (Receipt, error) {
	if state == "" || outcome == "" {
		return Receipt{}, core.Malformed
	}
	return k.TXWrite(ctx, b.scope, &b, key, "provider.turn."+state, struct {
		State   string
		Outcome string
		Usage   any
	}{state, outcome, usage}, func(tx pgx.Tx) (Receipt, error) {
		data, err := json.Marshal(struct {
			State   string `json:"state"`
			Outcome string `json:"outcome"`
			Usage   any    `json:"usage"`
		}{state, outcome, usage})
		if err != nil {
			return Receipt{}, err
		}
		id := newID()
		if _, err = tx.Exec(ctx, "INSERT INTO worker_observations(company_id,id,session_id,reason,data) VALUES($1,$2,$3,$4,$5)", b.scope.company, id, b.session, "provider_terminal", data); err != nil {
			return Receipt{}, err
		}
		if err = recordMaintenanceIncident(ctx, tx, b, maintenanceTurnFailure(state, outcome), id); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: id, Status: state}, nil
	})
}

// TXRecordProviderInitializationFailure records a provider-session lifecycle
// failure before a real turn exists. It is intentionally separate from
// provider.turn.* so Workbench consumers cannot mistake initialization
// failure for an inconclusive model turn.
func (k *Kernel) TXRecordProviderInitializationFailure(ctx context.Context, b Binding, evidence any, key string) (Receipt, error) {
	return k.TXRecordProviderRuntimeFailure(ctx, b, "provider.runtime.initialization_failed", "provider_initialization", evidence, key)
}

func (k *Kernel) TXRecordProviderThreadStartFailure(ctx context.Context, b Binding, evidence any, key string) (Receipt, error) {
	return k.TXRecordProviderRuntimeFailure(ctx, b, "provider.runtime.thread_start_failed", "provider_thread_start", evidence, key)
}

func (k *Kernel) TXRecordProviderRuntimeFailure(ctx context.Context, b Binding, eventKind, observationReason string, evidence any, key string) (Receipt, error) {
	if eventKind == "" || observationReason == "" || evidence == nil || key == "" {
		return Receipt{}, core.Malformed
	}
	return k.TXWrite(ctx, b.scope, &b, key, eventKind, evidence, func(tx pgx.Tx) (Receipt, error) {
		data, err := json.Marshal(evidence)
		if err != nil {
			return Receipt{}, err
		}
		id := newID()
		if _, err = tx.Exec(ctx, "INSERT INTO worker_observations(company_id,id,session_id,reason,data) VALUES($1,$2,$3,$4,$5)", b.scope.company, id, b.session, observationReason, data); err != nil {
			return Receipt{}, err
		}
		if err = recordMaintenanceIncident(ctx, tx, b, maintenanceRuntimeFailure(observationReason, evidence), id); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: id, Status: "initialization_failed"}, nil
	})
}

func (k *Kernel) TXAttachWorker(ctx context.Context, b Binding, p *runner.Process) error {
	id, pid := p.Identity()
	if id != b.session {
		return core.Denied
	}
	_, e := k.TXWrite(ctx, b.scope, nil, newID(), "worker.process_attached", id, func(tx pgx.Tx) (Receipt, error) {
		if _, e := k.checkSession(ctx, tx, b, false); e != nil {
			return Receipt{}, e
		}
		tag, e := tx.Exec(ctx, "UPDATE worker_sessions SET process_pid=$3 WHERE company_id=$1 AND id=$2 AND state IN ('restoring','validating') AND process_pid IS NULL", b.scope.company, id, pid)
		if e != nil {
			return Receipt{}, e
		}
		if tag.RowsAffected() != 1 {
			return Receipt{}, core.Denied
		}
		return Receipt{ID: id, Status: "attached"}, nil
	})
	return e
}

func (k *Kernel) Handover(ctx context.Context, b Binding) (HandoverBundle, error) {
	out := HandoverBundle{EmployeeID: b.employee, Contract: fixture.Revision}
	tx, e := k.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	if _, e = k.checkSession(ctx, tx, b, false); e != nil {
		return out, e
	}
	var task string
	e = tx.QueryRow(ctx, "SELECT task_id,tool_call_limit,tool_calls_used FROM worker_sessions WHERE company_id=$1 AND id=$2", b.scope.company, b.session).Scan(&task, &out.ToolBudget.Limit, &out.ToolBudget.Used)
	if e != nil {
		return out, e
	}
	out.ToolBudget.Remaining = -1
	if out.ToolBudget.Limit > 0 {
		out.ToolBudget.Remaining = out.ToolBudget.Limit - out.ToolBudget.Used
	}
	out.Task, e = taskRow(ctx, tx, b.scope, task)
	if e != nil {
		return out, e
	}
	e = tx.QueryRow(ctx, "SELECT digest,revision FROM worker_workspaces WHERE company_id=$1 AND task_id=$2", b.scope.company, task).Scan(&out.Workspace.Digest, &out.Workspace.Revision)
	if e != nil {
		return out, e
	}
	rows, e := tx.Query(ctx, "SELECT id,state FROM obligations WHERE company_id=$1 AND task_id=$2 ORDER BY id", b.scope.company, task)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var o Obligation
		if e = rows.Scan(&o.ID, &o.State); e != nil {
			rows.Close()
			return out, e
		}
		out.Obligations = append(out.Obligations, o)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return out, e
	}
	rows, e = tx.Query(ctx, `SELECT c.data FROM worker_checkpoints c JOIN worker_sessions s ON s.company_id=c.company_id AND s.id=c.session_id WHERE c.company_id=$1 AND s.task_id=$2 ORDER BY s.epoch,c.id`, b.scope.company, task)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return out, e
		}
		var c Checkpoint
		if e = json.Unmarshal(raw, &c); e != nil {
			rows.Close()
			return out, e
		}
		out.Checkpoints = append(out.Checkpoints, c)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return out, e
	}
	e = tx.QueryRow(ctx, "SELECT company_seq FROM companies WHERE id=$1", b.scope.company).Scan(&out.CompanySeq)
	if e != nil {
		return out, e
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	content, e := readBlob(k.root, b.scope.company, out.Workspace.Digest)
	out.Workspace.Content = string(content)
	return out, e
}
func (k *Kernel) Workspace(ctx context.Context, b Binding) (Workspace, error) {
	h, e := k.Handover(ctx, b)
	return h.Workspace, e
}

func (k *Kernel) TXReplace(ctx context.Context, b Binding, key, expected, content string) (Receipt, error) {
	receipt, _, err := k.txReplace(ctx, b, key, expected, 0, content, false)
	return receipt, err
}

// TXReplaceAtRevision applies product workspace CAS against both the content
// digest and monotonically increasing revision, preventing digest ABA writes.
func (k *Kernel) TXReplaceAtRevision(ctx context.Context, b Binding, key, expected string, expectedRevision int64, content string) (Receipt, error) {
	if expectedRevision < 1 {
		return Receipt{}, core.Malformed
	}
	receipt, _, err := k.txReplace(ctx, b, key, expected, expectedRevision, content, true)
	return receipt, err
}

func (k *Kernel) txReplace(ctx context.Context, b Binding, key, expected string, expectedRevision int64, content string, requireRevision bool) (Receipt, int64, error) {
	if err := core.ValidateContentSize(content); err != nil {
		return Receipt{}, 0, err
	}
	if len(content) == 0 {
		return Receipt{}, 0, core.TooLarge
	}
	tx, e := k.pool.Begin(ctx)
	if e != nil {
		return Receipt{}, 0, e
	}
	e = k.guard(ctx, tx, b.scope, &b)
	tx.Rollback(ctx)
	if e != nil {
		return Receipt{}, 0, e
	}
	digest, e := putBlob(k.root, b.scope.company, []byte(content))
	if e != nil {
		return Receipt{}, 0, e
	}
	receipt, err := k.TXWrite(ctx, b.scope, &b, key, "workspace.replace", []any{expected, expectedRevision, digest}, func(tx pgx.Tx) (Receipt, error) {
		if requireRevision {
			if _, stateErr := k.requireProductTaskWorking(ctx, tx, b); stateErr != nil {
				return Receipt{}, stateErr
			}
		}
		var nextRevision int64
		var tag pgx.Row
		if requireRevision {
			tag = tx.QueryRow(ctx, `UPDATE worker_workspaces w SET digest=$3,revision=revision+1
FROM worker_sessions s WHERE w.company_id=s.company_id AND w.task_id=s.task_id
AND s.company_id=$1 AND s.id=$2 AND w.digest=$4 AND w.revision=$5 RETURNING w.revision`, b.scope.company, b.session, digest, expected, expectedRevision)
		} else {
			tag = tx.QueryRow(ctx, `UPDATE worker_workspaces w SET digest=$3,revision=revision+1
FROM worker_sessions s WHERE w.company_id=s.company_id AND w.task_id=s.task_id
AND s.company_id=$1 AND s.id=$2 AND w.digest=$4 RETURNING w.revision`, b.scope.company, b.session, digest, expected)
		}
		e = tag.Scan(&nextRevision)
		if e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return Receipt{}, core.Conflict
			}
			return Receipt{}, e
		}
		receipt := Receipt{ID: digest, Status: "persisted"}
		if requireRevision {
			receipt.Revision = nextRevision
		}
		return receipt, nil
	})
	if err != nil {
		return Receipt{}, 0, err
	}
	return receipt, receipt.Revision, nil
}
