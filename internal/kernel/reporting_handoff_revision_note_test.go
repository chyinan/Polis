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

// 普通（非维护）任务返工时，新 revision 任务的 flow_note 应保留原工作单并只附最新负责人反馈，
// 不能带入审核任务自身的说明（其中含上一版提交全文）。
func TestOrdinaryReviseRevisionUsesAssignedWorkOrder(t *testing.T) {
	const workOrder = "原工作单：实现指派顺序。\n验收：空名单返回零项。"
	const reviewNote = "审核说明"
	cases := []struct {
		name       string
		parentNote string
		feedback   string
		stale      string
	}{
		{name: "first revise", parentNote: workOrder, feedback: "反馈"},
		{name: "replaces previous feedback", parentNote: workOrder + "\n\nLatest manager feedback: 旧反馈", feedback: "新反馈", stale: "旧反馈"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := &ordinaryReviseTx{parentNote: tc.parentNote}
			review := Task{ID: "review", Mission: "mission", Owner: "emp-planning", FlowPhase: "review", FlowNote: reviewNote}
			submission := []byte(`{"decision":"revise","instructions":"` + tc.feedback + `"}`)
			k := &Kernel{root: t.TempDir()}
			if err := k.handleManagerSubmission(context.Background(), tx, Scope{company: "company"}, review, submission); err != nil {
				t.Fatalf("return ordinary candidate: %v", err)
			}
			if tx.inserts != 1 {
				t.Fatalf("expected one revision task, got %d", tx.inserts)
			}
			if tx.owner != "emp-backend" {
				t.Fatalf("expected revision for emp-backend, got %q", tx.owner)
			}
			if want := workOrder + "\n\nLatest manager feedback: " + tc.feedback; tx.flowNote != want {
				t.Fatalf("unexpected revision note:\ngot  %q\nwant %q", tx.flowNote, want)
			}
			if strings.Contains(tx.flowNote, reviewNote) {
				t.Fatalf("revision note leaked review task note: %q", tx.flowNote)
			}
			if strings.Count(tx.flowNote, workOrder) != 1 || strings.Count(tx.flowNote, "Latest manager feedback: ") != 1 {
				t.Fatalf("expected one work order and one feedback paragraph, got %q", tx.flowNote)
			}
			if tc.stale != "" && strings.Contains(tx.flowNote, tc.stale) {
				t.Fatalf("superseded feedback was kept: %q", tx.flowNote)
			}
		})
	}
}

type ordinaryReviseTx struct {
	pgx.Tx
	parentNote string
	owner      string
	flowNote   string
	inserts    int
}

func (tx *ordinaryReviseTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	switch {
	case strings.HasPrefix(sql, "SELECT flow_parent,flow_generation") && args[1] == "review":
		return ordinaryReviseRow{"parent", int64(3)}
	case strings.HasPrefix(sql, "SELECT id,mission_id,owner,kind,state,generation,flow_phase,flow_note") && args[1] == "parent":
		return ordinaryReviseRow{"parent", "mission", "emp-backend", core.TaskKindCompat, "candidate", int64(3), "assigned", tx.parentNote}
	case strings.Contains(sql, "FROM task_validation_bindings"):
		return ordinaryReviseErrRow{pgx.ErrNoRows}
	case strings.HasPrefix(sql, "SELECT COALESCE(manager_id") && args[1] == "emp-backend":
		return ordinaryReviseRow{"emp-planning"}
	case strings.Contains(sql, "FROM maintenance_cases c JOIN companies"):
		return ordinaryReviseErrRow{pgx.ErrNoRows}
	case strings.HasPrefix(sql, "SELECT acceptance_contract FROM missions") && args[1] == "mission":
		return ordinaryReviseRow{[]byte(`{"revision":"text-acceptance@1","required_text":["done"]}`)}
	case strings.HasPrefix(sql, "UPDATE companies SET company_seq"):
		return ordinaryReviseRow{int64(1)}
	default:
		return ordinaryReviseErrRow{fmt.Errorf("unexpected query: %s (%v)", sql, args)}
	}
}

func (tx *ordinaryReviseTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "INSERT INTO tasks(company_id,id,mission_id,owner,kind,flow_parent") {
		tx.inserts++
		tx.owner = args[3].(string)
		tx.flowNote = args[7].(string)
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

type ordinaryReviseErrRow struct{ err error }

func (r ordinaryReviseErrRow) Scan(...any) error { return r.err }

type ordinaryReviseRow []any

func (r ordinaryReviseRow) Scan(dest ...any) error {
	if len(dest) != len(r) {
		return fmt.Errorf("scan %d destinations from %d values", len(dest), len(r))
	}
	for i, target := range dest {
		switch p := target.(type) {
		case *string:
			*p = r[i].(string)
		case *int64:
			*p = r[i].(int64)
		case *bool:
			*p = r[i].(bool)
		case *[]byte:
			*p = r[i].([]byte)
		case *core.TaskKind:
			*p = r[i].(core.TaskKind)
		default:
			return fmt.Errorf("unexpected scan destination %T", target)
		}
	}
	return nil
}
