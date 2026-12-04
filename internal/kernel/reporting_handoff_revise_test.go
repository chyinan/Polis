package kernel

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"polis/internal/core"
)

func TestMaintenanceRevisePreservesAssignedWorkOrder(t *testing.T) {
	const workOrder = "保留指派顺序。\n验收时空名单返回零项。"
	const feedback = "补充重复员工的断言。"
	const reviewNote = "审核候选提交及验证结果。"
	tx := &maintenanceReviseTx{workOrder: workOrder}
	review := Task{ID: "review", Mission: "mission", Owner: "emp-planning", FlowPhase: "review", FlowNote: reviewNote}
	submission := []byte(`{"decision":"revise","instructions":"` + feedback + `"}`)

	if err := (&Kernel{}).handleManagerSubmission(context.Background(), tx, Scope{company: "company"}, review, submission); err != nil {
		t.Fatalf("return maintenance candidate: %v", err)
	}
	if strings.Count(tx.flowNote, workOrder) != 1 {
		t.Fatalf("expected the complete original work order exactly once, got %q", tx.flowNote)
	}
	if strings.Count(tx.flowNote, feedback) != 1 || strings.Contains(tx.flowNote, reviewNote) {
		t.Fatalf("expected one copy of the latest feedback and no review task note, got %q", tx.flowNote)
	}
	if want := workOrder + "\n\nLatest manager feedback: " + feedback; tx.flowNote != want {
		t.Fatalf("expected feedback in a separate labeled paragraph, got %q", tx.flowNote)
	}
}

type maintenanceReviseTx struct {
	pgx.Tx
	workOrder string
	flowNote  string
}

func (tx *maintenanceReviseTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	switch {
	case strings.HasPrefix(sql, "SELECT flow_parent,flow_generation") && args[1] == "review":
		return maintenanceReviseRow{"parent", int64(3)}
	case strings.HasPrefix(sql, "SELECT id,mission_id,owner,kind,state,generation,flow_phase,flow_note") && args[1] == "parent":
		return maintenanceReviseRow{"parent", "mission", "emp-backend", core.TaskKindCompat, "candidate", int64(3), "assigned", tx.workOrder}
	case strings.Contains(sql, "FROM task_validation_bindings") && args[1] == "parent":
		return maintenanceReviseErrorRow{pgx.ErrNoRows}
	case strings.HasPrefix(sql, "SELECT COALESCE(manager_id") && args[1] == "emp-backend":
		return maintenanceReviseRow{"emp-planning"}
	case strings.Contains(sql, "FROM maintenance_cases c JOIN companies") && args[1] == "mission" && args[2] == "emp-backend":
		return maintenanceReviseRow{"maintenance-case", true, "candidate-commit", "candidate patch"}
	case strings.HasPrefix(sql, "SELECT COALESCE((SELECT payload") && args[1] == "parent":
		return maintenanceReviseRow{false}
	case strings.HasPrefix(sql, "UPDATE companies SET company_seq"):
		return maintenanceReviseRow{int64(1)}
	default:
		return maintenanceReviseErrorRow{fmt.Errorf("unexpected query: %s (%v)", sql, args)}
	}
}

func (tx *maintenanceReviseTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "UPDATE tasks SET state='ready',flow_phase='assigned',generation=generation+1,flow_note=") && args[1] == "parent" {
		tx.flowNote = args[2].(string)
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

type maintenanceReviseErrorRow struct {
	err error
}

func (r maintenanceReviseErrorRow) Scan(...any) error { return r.err }

type maintenanceReviseRow []any

func (r maintenanceReviseRow) Scan(dest ...any) error {
	for i, target := range dest {
		switch p := target.(type) {
		case *string:
			*p = r[i].(string)
		case *int64:
			*p = r[i].(int64)
		case *bool:
			*p = r[i].(bool)
		case *core.TaskKind:
			*p = r[i].(core.TaskKind)
		default:
			return fmt.Errorf("unexpected scan destination %T", target)
		}
	}
	return nil
}
