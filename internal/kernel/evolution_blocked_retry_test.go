package kernel

import (
	"strings"
	"testing"
)

func TestEvolutionBlockedActionRetriesWithinLimit(t *testing.T) {
	cases := []struct {
		name     string
		sessions int
		limit    int
		want     string
	}{
		{"zero sessions", 0, 2, "retry"},
		{"negative sessions", -1, 2, "retry"},
		{"one session", 1, 2, "retry"},
		{"at limit", 2, 2, "retry"},
		{"over limit", 3, 2, "close"},
		{"far over limit", 10, 2, "close"},
		{"limit one at boundary", 1, 1, "retry"},
		{"limit one over", 2, 1, "close"},
		{"limit zero with sessions", 1, 0, "close"},
	}
	for _, c := range cases {
		if got := evolutionBlockedAction(c.sessions, c.limit); got != c.want {
			t.Errorf("%s: evolutionBlockedAction(%d,%d)=%q, want %q", c.name, c.sessions, c.limit, got, c.want)
		}
	}
	if evolutionBlockedRetryLimit != 2 {
		t.Fatalf("retry limit = %d, want 2", evolutionBlockedRetryLimit)
	}
}

func TestEvolutionBlockedCloseSummaryIsChinese(t *testing.T) {
	s := evolutionBlockedSummary(3, 2)
	for _, want := range []string{"3", "上限", "2", "本轮关闭"} {
		if !strings.Contains(s, want) {
			t.Errorf("summary %q missing %q", s, want)
		}
	}
}
