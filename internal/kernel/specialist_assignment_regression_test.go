package kernel

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type specialistAssignmentRow string

func (r specialistAssignmentRow) Scan(dest ...any) error {
	*dest[0].(*string) = string(r)
	return nil
}

type specialistAssignmentTx struct {
	pgx.Tx
	notes map[string]string
}

func (tx *specialistAssignmentTx) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	return specialistAssignmentRow("emp-" + args[1].(string))
}

func (tx *specialistAssignmentTx) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	tx.notes[args[3].(string)] = args[7].(string)
	return pgconn.NewCommandTag("INSERT 0 0"), nil
}

func TestPairedSpecialistHandoffsNameActualPeer(t *testing.T) {
	tx := &specialistAssignmentTx{notes: make(map[string]string)}
	k := &Kernel{}
	if err := k.assignSpecialists(context.Background(), tx, Scope{}, Task{Owner: "emp-author"}, "emp-manager", "Review the candidate."); err != nil {
		t.Fatal(err)
	}
	for owner, peer := range map[string]string{"emp-frontend": "emp-review", "emp-review": "emp-frontend"} {
		note := tx.notes[owner]
		for _, want := range []string{"employee ID is " + peer + ".", "peer_send", "peer_receive at most twice"} {
			if !strings.Contains(note, want) {
				t.Errorf("handoff for %s lacks %q: %q", owner, want, note)
			}
		}
	}
}
