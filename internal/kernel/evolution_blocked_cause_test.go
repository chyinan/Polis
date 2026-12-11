package kernel

import (
	"strings"
	"testing"
)

func TestEvolutionFailureLabelKeepsOnlySafeCodes(t *testing.T) {
	cases := []struct{ kind, stop, want string }{
		{"timeout", "", "timeout"},
		{"acp_error", "", "acp_error"},
		{"stop_reason", "max_tokens", "stop_reason(max_tokens)"},
		{"stop_reason", "", "stop_reason"},
		{"stop_reason", "bad value with spaces", "stop_reason"},
		{"", "", "unknown"},
		{"token=sk-secret value", "", "unknown"},
		{strings.Repeat("a", 41), "", "unknown"},
	}
	for _, c := range cases {
		if got := evolutionFailureLabel(c.kind, c.stop); got != c.want {
			t.Errorf("evolutionFailureLabel(%q,%q)=%q, want %q", c.kind, c.stop, got, c.want)
		}
	}
}

func TestEvolutionFailureCausesAggregatesAndOrders(t *testing.T) {
	if got := evolutionFailureCauses(nil); got != "" {
		t.Fatalf("empty input = %q, want empty", got)
	}
	got := evolutionFailureCauses([]string{"timeout", "acp_error", "timeout", "", "stop_reason(max_tokens)"})
	want := "timeout×2, acp_error×1, stop_reason(max_tokens)×1, unknown×1"
	if got != want {
		t.Fatalf("causes = %q, want %q", got, want)
	}
}

func TestEvolutionBlockedSummaryWithCause(t *testing.T) {
	base := evolutionBlockedSummary(3, 2)
	if got := evolutionBlockedSummaryWithCause(3, 2, ""); got != base {
		t.Fatalf("empty cause changed summary: %q", got)
	}
	got := evolutionBlockedSummaryWithCause(3, 2, "timeout×2")
	for _, want := range []string{base, "失败原因", "timeout×2"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary %q missing %q", got, want)
		}
	}
}
