package workbench

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestReadCheckpointsKeepsSuccessorAfterBothSupervisorsStop(t *testing.T) {
	predecessor := stoppedHandoffCheckpoint{"z-old", "emp-old", "session-old", 12, 3}
	successor := stoppedHandoffCheckpoint{"a-new", "emp-new", "session-new", 2, 5}
	for _, tc := range []struct {
		name string
		rows []stoppedHandoffCheckpoint
	}{
		{"predecessor_first", []stoppedHandoffCheckpoint{predecessor, successor}},
		{"successor_first", []stoppedHandoffCheckpoint{successor, predecessor}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := stoppedHandoffTx{rows: tc.rows}
			selected, err := readCheckpoints(context.Background(), tx, "company", "mission")
			if err != nil {
				t.Fatal(err)
			}
			if len(selected) != 1 {
				t.Fatalf("selected %d checkpoints, want 1", len(selected))
			}
			got := selected[0]
			if got.ID != successor.id || got.EmployeeID != successor.employee ||
				got.SessionID != successor.session || got.SessionEpoch != successor.epoch {
				t.Fatalf("selected checkpoint %s, employee %s, session %s, epoch %d; want %s, %s, %s, %d",
					got.ID, got.EmployeeID, got.SessionID, got.SessionEpoch,
					successor.id, successor.employee, successor.session, successor.epoch)
			}
		})
	}
}

type stoppedHandoffCheckpoint struct {
	id, employee, session string
	epoch, generation     int64
}

type stoppedHandoffTx struct {
	pgx.Tx
	rows []stoppedHandoffCheckpoint
}

func (tx stoppedHandoffTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &stoppedHandoffRows{rows: tx.rows}, nil
}

type stoppedHandoffRows struct {
	pgx.Rows
	rows []stoppedHandoffCheckpoint
	next int
}

func (r *stoppedHandoffRows) Close() {}

func (r *stoppedHandoffRows) Err() error { return nil }

func (r *stoppedHandoffRows) Next() bool {
	if r.next == len(r.rows) {
		return false
	}
	r.next++
	return true
}

func (r *stoppedHandoffRows) Scan(dest ...any) error {
	row := r.rows[r.next-1]
	columns := []any{
		row.id, "planning-task", row.employee, row.session, "stopped",
		row.epoch, "digest", []byte(`{"kind":"progress","workspace_revision":4}`), "", row.generation,
	}
	// The baseline requests the same columns without the trailing generation.
	if len(dest) != len(columns)-1 && len(dest) != len(columns) {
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
