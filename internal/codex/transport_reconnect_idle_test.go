package codex

import (
	"context"
	"testing"
	"time"
)

func TestPostOutputReconnectUsesFullGraceNearIdleDeadline(t *testing.T) {
	lastOutput := time.Unix(1000, 0)
	disconnected := lastOutput.Add(85 * time.Second)
	total := lastOutput.Add(150 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), total)
	defer cancel()

	input := ReconnectDeadlineInput{
		Now:                      disconnected,
		Phase:                    PostFirstOutputReconnecting,
		ReconnectStarted:         disconnected,
		FirstValidOutputDeadline: lastOutput.Add(90 * time.Second),
		TotalTurnDeadline:        total,
		OuterDeadline:            lastOutput.Add(180 * time.Second),
		PostOutputGrace:          30 * time.Second,
	}
	fullGrace := effectiveReconnectDeadline(input)
	input.OuterDeadline = lastOutput.Add(95 * time.Second)
	cappedGrace := effectiveReconnectDeadline(input)

	for _, tc := range []struct {
		name      string
		reconnect time.Time
		want      time.Duration
	}{
		{"post-output reconnect", fullGrace, 115 * time.Second},
		{"normal streaming", time.Time{}, 90 * time.Second},
		{"reconnect capped by outer deadline", cappedGrace, 95 * time.Second},
	} {
		got, _ := nextTurnDeadline(ctx, true, input.FirstValidOutputDeadline, lastOutput, 90*time.Second, tc.reconnect)
		if elapsed := got.Sub(lastOutput); elapsed != tc.want {
			t.Errorf("%s: next read deadline = T+%s, want T+%s", tc.name, elapsed, tc.want)
		}
	}
}
