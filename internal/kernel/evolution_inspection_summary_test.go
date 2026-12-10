package kernel

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestEvolutionInspectionCarriesUserOutcomePastApprovalPreamble(t *testing.T) {
	const outcome = "接班员工曾重复处理已完成的任务。现在能从保存的下一步继续。"
	const ordinary = "普通单段结论保持完整。"
	const handoff = "接收交接后可继续未完成任务。"
	const title = "检查员工进程生命周期"
	preamble := "批准接收提交 15eac022820070be825bde308f489f8e6ce2c18e。" +
		strings.Repeat("请将该提交和验证结果归档至维护单 bbb71b074c5df0b791fac10ab92db862。", 5)
	tx := &inspectionSummaryTx{history: []inspectionHistoryRow{
		{title, "approved", "promoted", "promoted", preamble + "\n\n" + outcome + "\n\n技术证据"},
		{"检查普通记录", "approved", "promoted", "promoted", ordinary},
		{"检查普通交接", "approved", "promoted", "promoted", handoff + "\n\n技术证据"},
	}}
	if _, err := createEvolutionInspection(context.Background(), tx, Scope{company: "company"}); err != nil {
		t.Fatal(err)
	}
	want := title + " · promoted · promoted " + outcome
	if !strings.Contains(tx.description, want+"\n") {
		t.Fatalf("new inspection missing user outcome in %q: %s", want, tx.description)
	}
	if strings.Count(tx.description, outcome) != 1 || strings.Contains(tx.description, "技术证据") ||
		!strings.Contains(tx.description, "检查普通记录 · promoted · promoted "+ordinary+"\n") ||
		!strings.Contains(tx.description, "检查普通交接 · promoted · promoted "+handoff) {
		t.Fatalf("unexpected recent inspection records: %s", tx.description)
	}
}

type inspectionHistoryRow struct {
	title, status, displayStatus, reason, summary string
}

type inspectionSummaryTx struct {
	pgx.Tx
	history     []inspectionHistoryRow
	description string
}

type inspectionSummaryRow func(...any) error

func (r inspectionSummaryRow) Scan(dest ...any) error { return r(dest...) }

func (tx *inspectionSummaryTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return inspectionSummaryRow(func(dest ...any) error {
		switch {
		case strings.Contains(sql, "SELECT EXISTS"):
			*dest[0].(*bool) = false
		case strings.Contains(sql, "left(inspection_summary,160)"):
			*dest[0].(*int64) = int64(len(tx.history))
			var notes []string
			for _, row := range tx.history {
				preview := []rune(row.summary)
				if len(preview) > 160 {
					preview = preview[:160]
				}
				notes = append(notes, row.title+" · "+row.displayStatus+" · "+row.reason+" "+string(preview))
			}
			*dest[1].(*string) = strings.Join(notes, "\n")
		case strings.HasPrefix(sql, "SELECT count(*)"):
			*dest[0].(*int64) = int64(len(tx.history))
		default:
			return fmt.Errorf("unexpected query: %s", sql)
		}
		return nil
	})
}

func (tx *inspectionSummaryTx) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "operator_instructions") {
		return &inspectionSummaryRows{}, nil
	}
	if !strings.Contains(sql, "inspection_summary") {
		return nil, fmt.Errorf("unexpected history query: %s", sql)
	}
	return &inspectionSummaryRows{history: tx.history}, nil
}

func (tx *inspectionSummaryTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !strings.HasPrefix(sql, "INSERT INTO maintenance_cases") {
		return pgconn.CommandTag{}, fmt.Errorf("unexpected exec: %s", sql)
	}
	tx.description = args[3].(string)
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

type inspectionSummaryRows struct {
	pgx.Rows
	history []inspectionHistoryRow
	next    int
}

func (r *inspectionSummaryRows) Close()     {}
func (r *inspectionSummaryRows) Err() error { return nil }

func (r *inspectionSummaryRows) Next() bool {
	if r.next >= len(r.history) {
		return false
	}
	r.next++
	return true
}

func (r *inspectionSummaryRows) Scan(dest ...any) error {
	row := r.history[r.next-1]
	values := []string{row.title, row.status, row.displayStatus, row.reason, row.summary}
	for i, value := range values {
		*dest[i].(*string) = value
	}
	return nil
}
