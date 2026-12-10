package kernel

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestEvolutionInspectionHasNoFixedArea(t *testing.T) {
	oldAreas := []string{"任务交接与恢复", "任务验收与证据", "工具调用与错误处理", "会话压缩与工作上下文", "员工进程生命周期", "指派与负责人审核"}
	for count := range int64(len(oldAreas) + 1) {
		tx := &openInspectionTx{count: count}
		if _, err := createEvolutionInspection(context.Background(), tx, Scope{company: "company"}); err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("自主分析 #%d", count+1); tx.title != want {
			t.Fatalf("title = %q, want %q", tx.title, want)
		}
		for _, required := range []string{"终端", "并行", "动态任务目标", "新增独立命名测试在候选通过且基线全部通过", "基线失败而候选通过", "evolution_no_change"} {
			if !strings.Contains(tx.description, required) {
				t.Errorf("inspection #%d brief lacks %q: %s", count+1, required, tx.description)
			}
		}
		for _, area := range oldAreas {
			if strings.Contains(tx.title, area) || strings.Contains(tx.description, "检查"+area) || strings.Contains(tx.description, "后端的"+area) {
				t.Errorf("inspection #%d is still pinned to %s: %s / %s", count+1, area, tx.title, tx.description)
			}
		}
	}
}

type openInspectionTx struct {
	pgx.Tx
	count              int64
	title, description string
}

type openInspectionRow func(...any) error

func (r openInspectionRow) Scan(dest ...any) error { return r(dest...) }

func (tx *openInspectionTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return openInspectionRow(func(dest ...any) error {
		switch {
		case strings.Contains(sql, "SELECT EXISTS"):
			*dest[0].(*bool) = false
		case strings.HasPrefix(sql, "SELECT count(*)"):
			*dest[0].(*int64) = tx.count
		default:
			return fmt.Errorf("unexpected query: %s", sql)
		}
		return nil
	})
}

func (tx *openInspectionTx) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "FROM operator_instructions") {
		// No pending operator guidance in this scenario.
		return openInspectionRows{}, nil
	}
	if !strings.Contains(sql, "inspection_summary") {
		return nil, fmt.Errorf("unexpected history query: %s", sql)
	}
	return openInspectionRows{}, nil
}

func (tx *openInspectionTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !strings.HasPrefix(sql, "INSERT INTO maintenance_cases") {
		return pgconn.CommandTag{}, fmt.Errorf("unexpected exec: %s", sql)
	}
	tx.title, tx.description = args[2].(string), args[3].(string)
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

type openInspectionRows struct{ pgx.Rows }

func (openInspectionRows) Close()     {}
func (openInspectionRows) Err() error { return nil }
func (openInspectionRows) Next() bool { return false }
