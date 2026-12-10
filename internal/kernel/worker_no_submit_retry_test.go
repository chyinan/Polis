// pattern: Imperative Shell
package kernel

import (
	"context"
	"strings"
	"testing"
)

// A product worker that stops without submitting is re-dispatched (task back to
// 'ready') up to noSubmitRetryLimit times; the next silent stop blocks the task.
func TestProductWorkerStopWithoutSubmitRetriesThenBlocks(t *testing.T) {
	k, scope, task := prepareProductDeliveryTask(t)
	ctx := context.Background()

	for attempt := 1; attempt <= noSubmitRetryLimit+1; attempt++ {
		binding, process := activateProductDeliveryWorker(t, k, scope, task)
		stopProductDeliveryWorker(t, k, binding, process)

		var state, note string
		must(t, k.pool.QueryRow(ctx, "SELECT state,flow_note FROM tasks WHERE company_id=$1 AND id=$2", scope.company, task.ID).Scan(&state, &note))
		markers := strings.Count(note, noSubmitRetryMarker)

		wantState, wantMarkers := "ready", attempt
		if attempt > noSubmitRetryLimit {
			wantState, wantMarkers = "blocked", noSubmitRetryLimit
		}
		if state != wantState || markers != wantMarkers {
			t.Fatalf("attempt %d: state=%q markers=%d, want state=%q markers=%d (note=%q)", attempt, state, markers, wantState, wantMarkers, note)
		}
		if wantState == "ready" && !strings.Contains(note, noSubmitRetryNote) {
			t.Fatalf("attempt %d: retry note missing from flow_note: %q", attempt, note)
		}
	}
}
