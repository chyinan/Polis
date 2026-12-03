package workbench

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestReadCheckpointsAfterContractSupersession(t *testing.T) {
	old := contractHandoffCheckpoint{"z-r1", `{"kind":"qualified","workspace_revision":4,"validation_status":"PASS","finalization_state":"superseded_for_finalization"}`}
	progress := contractHandoffCheckpoint{"a-r2", `{"kind":"progress","workspace_revision":4,"finalization_state":"not_qualified"}`}
	qualified := contractHandoffCheckpoint{"b-r2", `{"kind":"qualified","workspace_revision":4,"validation_status":"PASS"}`}

	for _, tc := range []struct {
		name          string
		rows          []contractHandoffCheckpoint
		id            string
		kind          string
		state         string
		qualification string
	}{
		{"old_first", []contractHandoffCheckpoint{old, progress}, progress.id, "progress", "not_qualified", "progress"},
		{"progress_first", []contractHandoffCheckpoint{progress, old}, progress.id, "progress", "not_qualified", "progress"},
		{"historical_only", []contractHandoffCheckpoint{old}, old.id, "qualified", "superseded_for_finalization", "superseded"},
		{"valid_qualified", []contractHandoffCheckpoint{old, qualified}, qualified.id, "qualified", "persisted", "qualified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, err := readCheckpoints(context.Background(), contractHandoffTx{rows: tc.rows}, "company", "mission")
			if err != nil {
				t.Fatal(err)
			}
			if len(selected) != 1 {
				t.Fatalf("selected %d checkpoints, want 1", len(selected))
			}
			got, err := checkpointView(selected[0])
			if err != nil {
				t.Fatal(err)
			}
			if got.CheckpointID != tc.id || got.Kind != tc.kind || got.State != tc.state || got.QualificationState != tc.qualification {
				t.Fatalf("selected checkpoint %s, kind %s, state %s, qualification %s; want %s, %s, %s, %s",
					got.CheckpointID, got.Kind, got.State, got.QualificationState, tc.id, tc.kind, tc.state, tc.qualification)
			}
		})
	}
}

type contractHandoffCheckpoint struct {
	id, data string
}

type contractHandoffTx struct {
	pgx.Tx
	rows []contractHandoffCheckpoint
}

func (tx contractHandoffTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &contractHandoffRows{rows: tx.rows}, nil
}

type contractHandoffRows struct {
	pgx.Rows
	rows []contractHandoffCheckpoint
	next int
}

func (r *contractHandoffRows) Close() {}

func (r *contractHandoffRows) Err() error { return nil }

func (r *contractHandoffRows) Next() bool {
	if r.next == len(r.rows) {
		return false
	}
	r.next++
	return true
}

func (r *contractHandoffRows) Scan(dest ...any) error {
	row := r.rows[r.next-1]
	columns := []any{
		row.id, "planning-task", "employee", "session", "active",
		int64(3), "digest", []byte(row.data), "", int64(5),
	}
	if len(dest) != len(columns) {
		return fmt.Errorf("unexpected checkpoint column count %d", len(dest))
	}
	for i, target := range dest {
		switch ptr := target.(type) {
		case *string:
			*ptr = columns[i].(string)
		case *int64:
			*ptr = columns[i].(int64)
		case *[]byte:
			*ptr = columns[i].([]byte)
		default:
			return fmt.Errorf("unexpected checkpoint scan destination %T", target)
		}
	}
	return nil
}
