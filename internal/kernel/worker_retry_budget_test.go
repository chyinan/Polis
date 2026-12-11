// pattern: Functional Core
package kernel

import (
	"strings"
	"testing"
)

func TestRetryAttemptsCountsOnlyItsMarker(t *testing.T) {
	if got := retryAttempts("", noSubmitRetryMarker); got != 0 {
		t.Fatalf("empty note: got %d, want 0", got)
	}
	note := "base\n" + noSubmitRetryMarker + " a\n" + providerRetryMarker + " b\n" +
		noSubmitRetryMarker + " c\n" + providerRetryMarker + " d\n" + providerRetryMarker + " e"
	if got := retryAttempts(note, noSubmitRetryMarker); got != 2 {
		t.Fatalf("no-submit attempts: got %d, want 2", got)
	}
	if got := retryAttempts(note, providerRetryMarker); got != 3 {
		t.Fatalf("provider attempts: got %d, want 3", got)
	}
	if got := retryAttempts(note, ""); got != 0 {
		t.Fatalf("empty marker: got %d, want 0", got)
	}
}

func TestNextRetryStateReadyUntilLimit(t *testing.T) {
	flow := "initial"
	for attempt := 0; attempt < 2; attempt++ {
		state, next := nextRetryState(flow, noSubmitRetryMarker, noSubmitRetryNote, 2)
		if state != "ready" {
			t.Fatalf("attempt %d: state=%q, want ready", attempt, state)
		}
		want := flow + "\n" + noSubmitRetryMarker + " " + noSubmitRetryNote
		if next != want {
			t.Fatalf("attempt %d: note=%q, want %q", attempt, next, want)
		}
		flow = next
	}
	state, next := nextRetryState(flow, noSubmitRetryMarker, noSubmitRetryNote, 2)
	if state != "blocked" {
		t.Fatalf("third stop: state=%q, want blocked", state)
	}
	if next != flow {
		t.Fatalf("blocked must leave flow_note unchanged: %q vs %q", next, flow)
	}
	if strings.Count(next, noSubmitRetryMarker) != 2 {
		t.Fatalf("marker count changed: %q", next)
	}
}

func TestNextRetryStateProviderBudgetIndependent(t *testing.T) {
	flow := "x\n" + noSubmitRetryMarker + " a\n" + noSubmitRetryMarker + " b"
	if state, _ := nextRetryState(flow, noSubmitRetryMarker, noSubmitRetryNote, noSubmitRetryLimit); state != "blocked" {
		t.Fatalf("no-submit budget exhausted: state=%q, want blocked", state)
	}
	state, next := nextRetryState(flow, providerRetryMarker, providerRetryNote, providerRetryLimit)
	if state != "ready" {
		t.Fatalf("provider budget must be independent: state=%q, want ready", state)
	}
	if retryAttempts(next, providerRetryMarker) != 1 || retryAttempts(next, noSubmitRetryMarker) != 2 {
		t.Fatalf("unexpected markers after provider retry: %q", next)
	}
}
