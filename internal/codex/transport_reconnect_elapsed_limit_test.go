// pattern: Functional Core
package codex

import (
	"testing"
	"time"
)

// TestEffectiveReconnectDeadlineKeepsElapsedHardLimits verifies that hard
// limits which have already passed are not discarded in favor of later
// candidates. Baseline behavior skipped candidates before Now and returned a
// later deadline (or a zero value), letting the reconnect window exceed the
// hard limit.
func TestEffectiveReconnectDeadlineKeepsElapsedHardLimits(t *testing.T) {
	T := time.Unix(1000, 0)

	// (a) Post-output reconnect: outer deadline already elapsed by 1s while the
	// post-output grace (T+30s) and total deadline (T+120s) are still ahead.
	// Expected: the elapsed outer deadline T-1s.
	gotA := effectiveReconnectDeadline(ReconnectDeadlineInput{
		Now:               T,
		Phase:             PostFirstOutputReconnecting,
		ReconnectStarted:  T,
		PostOutputGrace:   30 * time.Second,
		TotalTurnDeadline: T.Add(120 * time.Second),
		OuterDeadline:     T.Add(-1 * time.Second),
	})
	if wantA := T.Add(-1 * time.Second); !gotA.Equal(wantA) {
		t.Fatalf("case a: deadline = %s, want elapsed outer deadline %s", gotA, wantA)
	}

	// (b) Pre-first-output reconnect: first-output deadline already elapsed by
	// 1s while total (T+120s) and outer (T+180s) are still ahead.
	// Expected: the elapsed first-output deadline T-1s.
	gotB := effectiveReconnectDeadline(ReconnectDeadlineInput{
		Now:                      T,
		Phase:                    PreFirstOutputReconnecting,
		ReconnectStarted:         T,
		FirstValidOutputDeadline: T.Add(-1 * time.Second),
		TotalTurnDeadline:        T.Add(120 * time.Second),
		OuterDeadline:            T.Add(180 * time.Second),
		PostOutputGrace:          30 * time.Second,
	})
	if wantB := T.Add(-1 * time.Second); !gotB.Equal(wantB) {
		t.Fatalf("case b: deadline = %s, want elapsed first-output deadline %s", gotB, wantB)
	}

	// (c) Pre-first-output reconnect: all hard limits elapsed, outer deadline
	// zero. Expected: the earliest elapsed limit T-2s, not a zero value.
	gotC := effectiveReconnectDeadline(ReconnectDeadlineInput{
		Now:                      T,
		Phase:                    PreFirstOutputReconnecting,
		ReconnectStarted:         T,
		FirstValidOutputDeadline: T.Add(-2 * time.Second),
		TotalTurnDeadline:        T.Add(-1 * time.Second),
		PostOutputGrace:          30 * time.Second,
	})
	if gotC.IsZero() {
		t.Fatal("case c: deadline is zero, want elapsed first-output deadline T-2s")
	}
	if wantC := T.Add(-2 * time.Second); !gotC.Equal(wantC) {
		t.Fatalf("case c: deadline = %s, want %s", gotC, wantC)
	}
}
