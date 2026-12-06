package kernel

import (
	"context"
	"strconv"
	"testing"
)

func TestUnlimitedEmployeeToolBudget(t *testing.T) {
	k, scope, _, task := prepareR05B5ProductTask(t)
	defer k.Close()
	ctx := context.Background()
	b, err := k.TXNewProductProviderWorkerWithToolBudget(ctx, scope, task.ID, "test/medium", 0)
	must(t, err)
	must(t, k.ValidateProductProviderAuthorizationBinding(ctx, b, "test/medium", 0))
	_, err = k.pool.Exec(ctx, "UPDATE worker_sessions SET state='active' WHERE company_id=$1 AND id=$2", scope.company, b.session)
	must(t, err)
	for i := 1; i <= 300; i++ {
		budget, err := k.TXConsumeToolCall(ctx, b, "call-"+strconv.Itoa(i), "work_current")
		must(t, err)
		if budget.Limit != 0 || budget.Used != int64(i) || budget.Remaining != -1 {
			t.Fatalf("call %d: %+v", i, budget)
		}
	}
}
