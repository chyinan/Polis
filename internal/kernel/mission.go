// pattern: Imperative Shell
package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/organization"
	"polis/internal/taskvalidation"
	"strings"
)

func (k *Kernel) TXCreateCompany(ctx context.Context, id string) (Scope, error) {
	if !core.ValidID(id) {
		return Scope{}, core.Malformed
	}
	// Historical CLI/probe callers retain idempotent company bootstrap
	// semantics; product creation uses the explicit organization transaction.
	scope := Scope{company: id}
	tx, e := k.pool.Begin(ctx)
	if e != nil {
		return scope, e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, "INSERT INTO companies(id,name,workspace_root) VALUES($1,$1,'.') ON CONFLICT DO NOTHING", id)
	if e != nil {
		return scope, e
	}
	if e = k.guard(ctx, tx, scope, nil); e != nil {
		return scope, e
	}
	for _, emp := range organization.DefaultRoster() {
		_, e = tx.Exec(ctx, `INSERT INTO employees(company_id,id,display_name,role_name,model_profile,standby,enabled)
VALUES($1,$2,$3,$4,$5,$6,true) ON CONFLICT DO NOTHING`, id, emp.ID, emp.DisplayName, emp.Role, emp.ModelProfile, emp.Standby)
		if e != nil {
			return scope, e
		}
	}
	return scope, tx.Commit(ctx)
}
func (k *Kernel) TXCreateMission(ctx context.Context, s Scope, id string) error {
	if !core.ValidID(id) || len(id) > 70 {
		return core.Malformed
	}
	_, e := k.TXWrite(ctx, s, nil, "draft-"+id, "mission.draft", id, func(tx pgx.Tx) (Receipt, error) {
		_, e := tx.Exec(ctx, "INSERT INTO missions(company_id,id,title,goal,contract) VALUES($1,$2,$3,$4,$5)", s.company, id, id, "Mission "+id, core.Contract)
		return Receipt{ID: id, Status: "draft"}, e
	})
	return e
}

func (k *Kernel) TXCreateMissionGoal(ctx context.Context, s Scope, title, goal, key string) (Receipt, error) {
	return k.TXCreateMissionGoalWithAcceptance(ctx, s, title, goal, nil, key)
}

func (k *Kernel) TXCreateMissionGoalWithAcceptance(ctx context.Context, s Scope, title, goal string, acceptance *taskvalidation.AcceptanceContract, key string) (Receipt, error) {
	if strings.TrimSpace(title) == "" || len(title) > 200 || strings.TrimSpace(goal) == "" || len(goal) > core.MaxContent {
		return Receipt{}, core.Malformed
	}
	if taskvalidation.ValidateContract(acceptance) != nil {
		return Receipt{}, core.Malformed
	}
	return k.TXWrite(ctx, s, nil, key, "mission.create", struct {
		Title              string
		Goal               string
		AcceptanceContract *taskvalidation.AcceptanceContract
	}{title, goal, acceptance}, func(tx pgx.Tx) (Receipt, error) {
		return insertMissionGoal(ctx, tx, s, title, goal, acceptance)
	})
}

func insertMissionGoal(ctx context.Context, tx pgx.Tx, s Scope, title, goal string, acceptance *taskvalidation.AcceptanceContract) (Receipt, error) {
	id := newID()
	var acceptanceJSON []byte
	var err error
	if acceptance != nil {
		acceptanceJSON, err = json.Marshal(acceptance)
		if err != nil {
			return Receipt{}, err
		}
	}
	_, err = tx.Exec(ctx, "INSERT INTO missions(company_id,id,title,goal,contract,acceptance_contract) VALUES($1,$2,$3,$4,$5,$6)", s.company, id, title, goal, core.Contract, acceptanceJSON)
	return Receipt{ID: id, Status: "draft"}, err
}

type MissionDetails struct {
	ID, Title, Goal, State string
	Collaborative          bool
	AcceptanceContract     *taskvalidation.AcceptanceContract
}

func (k *Kernel) MissionDetails(ctx context.Context, s Scope, id string) (MissionDetails, error) {
	var details MissionDetails
	var acceptanceJSON []byte
	err := k.pool.QueryRow(ctx, "SELECT id,title,goal,state,collaborative,acceptance_contract FROM missions WHERE company_id=$1 AND id=$2", s.company, id).Scan(&details.ID, &details.Title, &details.Goal, &details.State, &details.Collaborative, &acceptanceJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return MissionDetails{}, core.OutOfScope
	}
	if err == nil && len(acceptanceJSON) > 0 {
		var acceptance taskvalidation.AcceptanceContract
		if json.Unmarshal(acceptanceJSON, &acceptance) != nil || taskvalidation.ValidateContract(&acceptance) != nil {
			return MissionDetails{}, core.Integrity
		}
		details.AcceptanceContract = &acceptance
	}
	return details, err
}

func (k *Kernel) TXPrepareProductTask(ctx context.Context, s Scope, missionID, goal, key string) (Task, error) {
	return k.PrepareAssignedProductTask(ctx, s, missionID, goal, key, core.EmployeeBackendID)
}

func (k *Kernel) PrepareAssignedProductTask(ctx context.Context, s Scope, missionID, goal, key, owner string) (Task, error) {
	if !core.IsProductProviderExecutableTask(core.TaskKindCompat, owner) {
		return Task{}, core.Malformed
	}
	if !core.ValidID(missionID) || strings.TrimSpace(goal) == "" || len(goal) > core.MaxContent {
		return Task{}, core.Malformed
	}
	content := "# Mission " + missionID + "\n\nGoal: " + goal + "\n"
	digest, err := putBlob(k.root, s.company, []byte(content))
	if err != nil {
		return Task{}, err
	}
	receipt, err := k.TXWrite(ctx, s, nil, key, "mission.task.prepare", struct {
		Mission string
		Digest  string
	}{missionID, digest}, func(tx pgx.Tx) (Receipt, error) {
		state, acceptanceJSON, err := readDispatchableMission(ctx, tx, s, missionID, true, owner)
		if err != nil {
			return Receipt{}, err
		} else if state != "active" {
			return Receipt{}, core.ConflictError{Reason: "mission is not active", CurrentState: state}
		}
		var acceptance *taskvalidation.AcceptanceContract
		if len(acceptanceJSON) > 0 {
			acceptance = new(taskvalidation.AcceptanceContract)
			if json.Unmarshal(acceptanceJSON, acceptance) != nil || taskvalidation.ValidateContract(acceptance) != nil {
				return Receipt{}, core.Integrity
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE tasks SET state='completed',plan=jsonb_build_object('template','company-roster') WHERE company_id=$1 AND mission_id=$2 AND kind='bootstrap_plan' AND state='ready'", s.company, missionID); err != nil {
			return Receipt{}, err
		}
		taskID := newID()
		if _, err := tx.Exec(ctx, "INSERT INTO tasks(company_id,id,mission_id,owner,kind) VALUES($1,$2,$3,$4,$5)", s.company, taskID, missionID, owner, core.TaskKindCompat); err != nil {
			return Receipt{}, err
		}
		validationBinding, err := taskvalidation.Bind(taskID, missionID, acceptance)
		if err != nil {
			return Receipt{}, core.Integrity
		}
		if validationBinding != nil {
			contractJSON, marshalErr := json.Marshal(validationBinding.Contract)
			if marshalErr != nil {
				return Receipt{}, marshalErr
			}
			if _, err = tx.Exec(ctx, `INSERT INTO task_validation_bindings(company_id,task_id,mission_id,acceptance_revision,runner_kind,runner_revision,configuration_digest,contract)
VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, s.company, taskID, missionID, validationBinding.AcceptanceRevision, validationBinding.RunnerKind, validationBinding.RunnerRevision, validationBinding.ConfigurationDigest, contractJSON); err != nil {
				return Receipt{}, err
			}
		}
		if _, err := tx.Exec(ctx, "INSERT INTO worker_workspaces(company_id,task_id,digest) VALUES($1,$2,$3)", s.company, taskID, digest); err != nil {
			return Receipt{}, err
		}
		if err = k.prepareManagerPlan(ctx, tx, s, missionID, taskID, owner, goal); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: taskID, Status: "ready"}, nil
	})
	if err != nil {
		return Task{}, err
	}
	return k.taskByID(ctx, s, receipt.ID)
}

func (k *Kernel) taskByID(ctx context.Context, s Scope, id string) (Task, error) {
	tx, err := k.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)
	task, err := taskRow(ctx, tx, s, id)
	if err != nil {
		return Task{}, err
	}
	return task, tx.Commit(ctx)
}
func missionState(ctx context.Context, tx pgx.Tx, s Scope, id string) (string, error) {
	var state string
	e := tx.QueryRow(ctx, "SELECT state FROM missions WHERE company_id=$1 AND id=$2", s.company, id).Scan(&state)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", core.OutOfScope
	}
	return state, e
}

// Check the group mandate in the same database snapshot as the mission state.
// Archived and pre-mandate repairs may still need cancellation, so this check
// applies only when activating a mission or dispatching one of its workers.
func readDispatchableMission(ctx context.Context, tx pgx.Tx, s Scope, id string, permitsRepair bool, employeeID string) (string, []byte, error) {
	var state string
	var acceptance []byte
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT m.state,m.acceptance_contract, c.id IS NULL OR
 (co.self_evolution AND co.state='active' AND $3 AND ($4='' OR c.employee_id=$4)
 AND (NOT c.is_evolution OR (co.evolution_enabled AND co.evolution_base_commit=c.base_commit AND EXISTS (
  SELECT 1 FROM employees e JOIN employees boss ON boss.company_id=e.company_id AND boss.id=e.manager_id AND boss.enabled
  WHERE e.company_id=c.company_id AND e.id=c.employee_id AND e.enabled AND NOT e.standby))))
FROM missions m JOIN companies co ON co.id=m.company_id
LEFT JOIN maintenance_cases c ON c.company_id=m.company_id AND c.mission_id=m.id
WHERE m.company_id=$1 AND m.id=$2`, s.company, id, permitsRepair, employeeID).Scan(&state, &acceptance, &allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, core.OutOfScope
	}
	if err != nil {
		return "", nil, err
	}
	if !allowed {
		return "", nil, core.Denied
	}
	return state, acceptance, nil
}

func (k *Kernel) TXStartMission(ctx context.Context, s Scope, id, key string) (Receipt, error) {
	return k.TXWrite(ctx, s, nil, key, "mission.start", id, func(tx pgx.Tx) (Receipt, error) {
		state, _, e := readDispatchableMission(ctx, tx, s, id, false, "")
		if e != nil {
			return Receipt{}, e
		}
		if state == "succeeded" {
			return Receipt{}, core.Denied
		}
		if state != "draft" {
			var activation string
			e = tx.QueryRow(ctx, "SELECT activation_id FROM missions WHERE company_id=$1 AND id=$2", s.company, id).Scan(&activation)
			return Receipt{ID: activation, Status: state}, e
		}
		var occupied bool
		e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))", s.company).Scan(&occupied)
		if e != nil {
			return Receipt{}, e
		}
		if occupied {
			return Receipt{}, core.Conflict
		}
		activation := newID()
		_, e = tx.Exec(ctx, "UPDATE missions SET state='active',activation_id=$3 WHERE company_id=$1 AND id=$2", s.company, id, activation)
		if e != nil {
			return Receipt{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO tasks(company_id,id,mission_id,owner,kind) SELECT company_id,$2,$3,id,'bootstrap_plan' FROM employees WHERE company_id=$1 AND enabled ORDER BY (id='emp-planning') DESC,id LIMIT 1", s.company, newID(), id)
		return Receipt{ID: activation, Status: "active"}, e
	})
}

func (k *Kernel) TXStartMissionCommand(ctx context.Context, s Scope, id, key string) (Receipt, error) {
	return k.StartMissionWithWorkers(ctx, s, id, key, false)
}
func (k *Kernel) StartMissionWithWorkers(ctx context.Context, s Scope, id, key string, collaborative bool) (Receipt, error) {
	var input any = id
	if collaborative {
		input = []string{id, "collaborative"}
	}
	return k.TXWrite(ctx, s, nil, key, "mission.start", input, func(tx pgx.Tx) (Receipt, error) {
		state, _, err := readDispatchableMission(ctx, tx, s, id, !collaborative, "")
		if err != nil {
			return Receipt{}, err
		}
		if state != "draft" {
			return Receipt{}, core.ConflictError{Reason: "mission is already " + state, CurrentState: state}
		}
		var occupied bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))", s.company).Scan(&occupied); err != nil {
			return Receipt{}, err
		}
		if occupied {
			return Receipt{}, core.ConflictError{Reason: "company already has an active mission", CurrentState: "occupied"}
		}
		activation := newID()
		if _, err = tx.Exec(ctx, "UPDATE missions SET state='active',activation_id=$3,collaborative=$4 WHERE company_id=$1 AND id=$2", s.company, id, activation, collaborative); err != nil {
			return Receipt{}, err
		}
		_, err = tx.Exec(ctx, "INSERT INTO tasks(company_id,id,mission_id,owner,kind) SELECT company_id,$2,$3,id,'bootstrap_plan' FROM employees WHERE company_id=$1 AND enabled ORDER BY (id='emp-planning') DESC,id LIMIT 1", s.company, newID(), id)
		return Receipt{ID: id, Status: "active"}, err
	})
}

func (k *Kernel) TXCancelMission(ctx context.Context, s Scope, id, key string) (Receipt, error) {
	return k.TXWrite(ctx, s, nil, key, "mission.cancel", id, func(tx pgx.Tx) (Receipt, error) {
		state, err := missionState(ctx, tx, s, id)
		if err != nil {
			return Receipt{}, err
		}
		if state != "active" && state != "paused" {
			return Receipt{}, core.ConflictError{Reason: "mission cannot be cancelled from " + state, CurrentState: state}
		}
		var live bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM worker_sessions s JOIN tasks t ON t.company_id=s.company_id AND t.id=s.task_id WHERE s.company_id=$1 AND t.mission_id=$2 AND s.state!='stopped')", s.company, id).Scan(&live); err != nil {
			return Receipt{}, err
		}
		if live {
			return Receipt{}, core.ConflictError{Reason: "mission still has a live worker session", CurrentState: state}
		}
		if _, err = tx.Exec(ctx, "UPDATE missions SET state='cancelled' WHERE company_id=$1 AND id=$2 AND state IN ('active','paused')", s.company, id); err != nil {
			return Receipt{}, err
		}
		if _, err = tx.Exec(ctx, "UPDATE tasks SET state='cancelled' WHERE company_id=$1 AND mission_id=$2 AND state NOT IN ('completed','cancelled')", s.company, id); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: id, Status: "cancelled"}, nil
	})
}

func (k *Kernel) MissionBootstrapTask(ctx context.Context, s Scope, id string) (Task, error) {
	tx, err := k.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)
	var task Task
	err = tx.QueryRow(ctx, "SELECT t.id,t.mission_id,t.owner,t.kind,t.state,t.generation FROM tasks t WHERE t.company_id=$1 AND t.mission_id=$2 AND t.kind=$3 ORDER BY t.id LIMIT 1", s.company, id, core.TaskKindBootstrapPlan).Scan(&task.ID, &task.Mission, &task.Owner, &task.Kind, &task.State, &task.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, core.OutOfScope
	}
	if err != nil {
		return Task{}, err
	}
	return task, tx.Commit(ctx)
}
func (k *Kernel) TXSetPaused(ctx context.Context, s Scope, id string, paused bool) error {
	_, e := k.TXWrite(ctx, s, nil, newID(), "mission.pause", struct {
		ID     string
		Paused bool
	}{id, paused}, func(tx pgx.Tx) (Receipt, error) {
		state, e := missionState(ctx, tx, s, id)
		if e != nil {
			return Receipt{}, e
		}
		if state != "active" && state != "paused" {
			return Receipt{}, core.Denied
		}
		state = "active"
		if paused {
			state = "paused"
		}
		_, e = tx.Exec(ctx, "UPDATE missions SET state=$3 WHERE company_id=$1 AND id=$2", s.company, id, state)
		return Receipt{ID: id, Status: state}, e
	})
	return e
}
func (k *Kernel) BindFake(ctx context.Context, s Scope, employee string) (Binding, error) {
	b := Binding{scope: s, employee: employee, incarnation: k.incarnation}
	e := k.pool.QueryRow(ctx, "SELECT epoch FROM employees WHERE company_id=$1 AND id=$2", s.company, employee).Scan(&b.epoch)
	if errors.Is(e, pgx.ErrNoRows) {
		e = core.OutOfScope
	}
	return b, e
}
func taskRow(ctx context.Context, tx pgx.Tx, s Scope, id string) (Task, error) {
	var t Task
	e := tx.QueryRow(ctx, "SELECT id,mission_id,owner,kind,state,generation,flow_phase,flow_note FROM tasks WHERE company_id=$1 AND id=$2", s.company, id).Scan(&t.ID, &t.Mission, &t.Owner, &t.Kind, &t.State, &t.Generation, &t.FlowPhase, &t.FlowNote)
	if errors.Is(e, pgx.ErrNoRows) {
		e = core.OutOfScope
	}
	if e != nil {
		return t, e
	}
	var contractJSON []byte
	var binding taskvalidation.Binding
	e = tx.QueryRow(ctx, `SELECT task_id,mission_id,acceptance_revision,runner_kind,runner_revision,configuration_digest,contract
FROM task_validation_bindings WHERE company_id=$1 AND task_id=$2`, s.company, id).Scan(&binding.TaskID, &binding.MissionID, &binding.AcceptanceRevision, &binding.RunnerKind, &binding.RunnerRevision, &binding.ConfigurationDigest, &contractJSON)
	if errors.Is(e, pgx.ErrNoRows) {
		return t, nil
	}
	if e != nil {
		return t, e
	}
	if json.Unmarshal(contractJSON, &binding.Contract) != nil {
		return t, core.Integrity
	}
	t.ValidationBinding = &binding
	return t, e
}
func checkWork(ctx context.Context, tx pgx.Tx, b Binding, w Task) (Task, error) {
	t, e := taskRow(ctx, tx, b.scope, w.ID)
	if e != nil {
		return t, e
	}
	if t.Owner != b.employee {
		return t, core.Denied
	}
	if t.Generation != w.Generation {
		return t, core.Conflict
	}
	state, e := missionState(ctx, tx, b.scope, t.Mission)
	if e != nil {
		return t, e
	}
	if state != "active" {
		return t, core.Denied
	}
	return t, nil
}
func (k *Kernel) TXClaim(ctx context.Context, b Binding) (Task, error) {
	tx, e := k.pool.Begin(ctx)
	if e != nil {
		return Task{}, e
	}
	defer tx.Rollback(ctx)
	if e = k.guard(ctx, tx, b.scope, &b); e != nil {
		return Task{}, e
	}
	var t Task
	e = tx.QueryRow(ctx, `SELECT t.id,t.mission_id,t.owner,t.kind,t.state,t.generation,t.flow_phase,t.flow_note FROM tasks t JOIN missions m ON m.company_id=t.company_id AND m.id=t.mission_id WHERE t.company_id=$1 AND t.owner=$2 AND t.kind IN ('bootstrap_plan','compute','peer_backend','peer_frontend') AND t.state='ready' AND m.state='active' AND NOT EXISTS(SELECT 1 FROM tasks x WHERE x.company_id=t.company_id AND x.owner=t.owner AND x.state='working') ORDER BY t.id LIMIT 1`, b.scope.company, b.employee).Scan(&t.ID, &t.Mission, &t.Owner, &t.Kind, &t.State, &t.Generation, &t.FlowPhase, &t.FlowNote)
	if errors.Is(e, pgx.ErrNoRows) {
		return Task{}, core.Denied
	}
	if e != nil {
		return t, e
	}
	t.Generation++
	t.State = "working"
	_, e = tx.Exec(ctx, "UPDATE tasks SET state='working',generation=$3 WHERE company_id=$1 AND id=$2", b.scope.company, t.ID, t.Generation)
	if e != nil {
		return t, e
	}
	if e = appendEvent(ctx, tx, b.scope, "fake.claim", t); e != nil {
		return t, e
	}
	return t, tx.Commit(ctx)
}
