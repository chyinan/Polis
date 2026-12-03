package kernel

import (
	"context"
	"testing"
)

func TestManagerPlansReviewsAndReturnsWork(t *testing.T) {
	k, scope, _, original := prepareR05B5ProductTask(t)
	defer k.Close()
	ctx := context.Background()
	_, setupErr := k.pool.Exec(ctx, "UPDATE employees SET standby=true WHERE company_id=$1 AND role_name IN ('frontend','review')", scope.company)
	must(t, setupErr)
	_, err := k.pool.Exec(ctx, "UPDATE employees SET manager_id='emp-planning' WHERE company_id=$1 AND id=$2", scope.company, original.Owner)
	must(t, err)
	tx, err := k.pool.Begin(ctx)
	must(t, err)
	defer tx.Rollback(ctx)
	must(t, k.prepareManagerPlan(ctx, tx, scope, original.Mission, original.ID, original.Owner, "Build the requested feature"))
	must(t, tx.Commit(ctx))
	find := func(phase, parent string) Task {
		var id string
		err := k.pool.QueryRow(ctx, "SELECT id FROM tasks WHERE company_id=$1 AND flow_parent=$2 AND flow_phase=$3", scope.company, parent, phase).Scan(&id)
		must(t, err)
		task, err := k.taskByID(ctx, scope, id)
		must(t, err)
		return task
	}
	decide := func(task Task, decision string) {
		tx, err := k.pool.Begin(ctx)
		must(t, err)
		defer tx.Rollback(ctx)
		_, err = tx.Exec(ctx, "UPDATE tasks SET state='candidate' WHERE company_id=$1 AND id=$2", scope.company, task.ID)
		must(t, err)
		must(t, k.handleManagerSubmission(ctx, tx, scope, task, []byte(`{"decision":"`+decision+`","instructions":"test directions"}`)))
		must(t, tx.Commit(ctx))
	}
	submit := func(task Task) Task {
		_, err := k.pool.Exec(ctx, "UPDATE tasks SET state='candidate' WHERE company_id=$1 AND id=$2", scope.company, task.ID)
		must(t, err)
		must(t, k.enqueueManagerReview(ctx, scope, task))
		must(t, k.enqueueManagerReview(ctx, scope, task))
		return find("review", task.ID)
	}
	plan := find("plan", original.ID)
	if plan.Owner != "emp-planning" {
		t.Fatal(plan.Owner)
	}
	decide(plan, "plan")
	assigned, err := k.taskByID(ctx, scope, original.ID)
	must(t, err)
	if assigned.FlowPhase != "assigned" || assigned.FlowNote != "test directions" {
		t.Fatal(assigned)
	}
	review := submit(assigned)
	decide(review, "revise")
	revision := find("revision", review.ID)
	if revision.Owner != original.Owner {
		t.Fatal(revision.Owner)
	}
	finalReview := submit(revision)
	decide(finalReview, "approve")
	result, err := k.taskByID(ctx, scope, revision.ID)
	must(t, err)
	if result.State != "completed" {
		t.Fatal(result.State)
	}
}
