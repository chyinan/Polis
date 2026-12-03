package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/taskvalidation"
)

func TestCurrentProductValidationSelectsCurrentRevisionAfterResave(t *testing.T) {
	task := Task{ID: "task", Mission: "mission", Kind: core.TaskKindCompat}
	binding := Binding{scope: Scope{company: "company"}, session: "session"}
	const digest = "same-content"

	receipt := func(id string, revision int64, passed bool) resaveValidationRow {
		result := taskvalidation.Result{
			TaskID: task.ID, MissionID: task.Mission, ConfigurationDigest: "binding",
			WorkspaceDigest: digest, WorkspaceRevision: revision,
			SessionID: binding.session, Epoch: 1,
		}
		if passed {
			result.Status = taskvalidation.StatusPass
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return resaveValidationRow{id, passed, raw}
	}
	old := receipt("old-check", 2, true)
	current := receipt("current-check", 3, true)
	failed := receipt("failed-check", 3, false)

	for _, tc := range []struct {
		name string
		rows []resaveValidationRow
		want string
	}{
		{"older PASS first", []resaveValidationRow{old, current}, "current-check"},
		{"current PASS first", []resaveValidationRow{current, old}, "current-check"},
		{"older PASS only", []resaveValidationRow{old}, ""},
		{"older PASS and current failure", []resaveValidationRow{old, failed}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &resaveValidationTx{
				metadata: resaveValidationRow{task.ID, "working", task.Mission, digest, int64(3), int64(1), "binding", "runner@1"},
				checks:   tc.rows,
			}
			got, err := (&Kernel{}).currentProductValidation(context.Background(), tx, binding, task, digest)
			if tc.want == "" {
				if err == nil || got.CheckID != "" {
					t.Fatalf("expected delivery rejection without a current PASS, got %+v, %v", got, err)
				}
				return
			}
			if err != nil || got.CheckID != tc.want || got.WorkspaceRevision != 3 {
				t.Fatalf("expected current PASS %q at revision 3, got %+v, %v", tc.want, got, err)
			}
		})
	}
}

type resaveValidationTx struct {
	pgx.Tx
	metadata resaveValidationRow
	checks   []resaveValidationRow
}

func (tx *resaveValidationTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if strings.HasPrefix(sql, "SELECT count(*)") {
		return resaveValidationRow{len(tx.checks)}
	}
	return tx.metadata
}

func (tx *resaveValidationTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &resaveValidationRows{checks: tx.checks}, nil
}

type resaveValidationRows struct {
	pgx.Rows
	checks []resaveValidationRow
	next   int
}

func (r *resaveValidationRows) Close()     {}
func (r *resaveValidationRows) Err() error { return nil }

func (r *resaveValidationRows) Next() bool {
	if r.next == len(r.checks) {
		return false
	}
	r.next++
	return true
}

func (r *resaveValidationRows) Scan(dest ...any) error {
	return r.checks[r.next-1].Scan(dest...)
}

type resaveValidationRow []any

func (r resaveValidationRow) Scan(dest ...any) error {
	for i, target := range dest {
		switch p := target.(type) {
		case *string:
			*p = r[i].(string)
		case *int:
			*p = r[i].(int)
		case *int64:
			*p = r[i].(int64)
		case *bool:
			*p = r[i].(bool)
		case *[]byte:
			*p = r[i].([]byte)
		default:
			panic("unexpected validation scan destination")
		}
	}
	return nil
}
