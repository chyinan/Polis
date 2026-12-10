package kernel

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type guidanceApplyTx struct {
	pgx.Tx
	description string
	execs       []string
	ids         []string
}

func (tx *guidanceApplyTx) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	return inspectionSummaryRow(func(dest ...any) error {
		*dest[0].(*string) = tx.description
		return nil
	})
}

func (tx *guidanceApplyTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tx.execs = append(tx.execs, sql)
	tx.ids = args[1].([]string)
	return pgconn.NewCommandTag("UPDATE 2"), nil
}

func TestPromotionAppliesOnlyRecordedGuidance(t *testing.T) {
	a := strings.Repeat("a", 32)
	b := strings.Repeat("b", 32)
	tx := &guidanceApplyTx{description: "老板指导\n近期检查记录\nx\n" + guidanceMarker + a + "," + b + ",not-an-id"}
	if err := applyEvolutionGuidance(context.Background(), tx, "company", "case"); err != nil {
		t.Fatal(err)
	}
	if len(tx.execs) != 1 || !strings.Contains(tx.execs[0], "state='applied'") || !strings.Contains(tx.execs[0], "state='pending'") {
		t.Fatalf("unexpected update: %v", tx.execs)
	}
	if len(tx.ids) != 2 || tx.ids[0] != a || tx.ids[1] != b {
		t.Fatalf("applied ids %v", tx.ids)
	}
}

func TestPromotionWithoutGuidanceChangesNothing(t *testing.T) {
	tx := &guidanceApplyTx{description: "本轮没有预设方向。"}
	if err := applyEvolutionGuidance(context.Background(), tx, "company", "case"); err != nil {
		t.Fatal(err)
	}
	if len(tx.execs) != 0 {
		t.Fatalf("unexpected update: %v", tx.execs)
	}
}
