package kernel

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDelegationTerminalNoticeBlocked(t *testing.T) {
	for _, state := range []string{"blocked", "cancelled"} {
		body, ok := delegationTerminalNotice("assigned", "parent-1", "emp-frontend", "emp-backend", "child-9", "实现登录页", state)
		if !ok {
			t.Fatalf("state %q must notify the delegator", state)
		}
		for _, want := range []string{state, "child-9", "实现登录页", "work_current"} {
			if !strings.Contains(body, want) {
				t.Errorf("body %q missing %q", body, want)
			}
		}
	}
}

func TestDelegationTerminalNoticeIgnoresOtherStates(t *testing.T) {
	for _, state := range []string{"ready", "working", "candidate", ""} {
		if _, ok := delegationTerminalNotice("assigned", "parent-1", "emp-a", "emp-b", "c", "g", state); ok {
			t.Errorf("state %q must not notify", state)
		}
	}
	for _, phase := range []string{"plan", "review", "work", "revision", "impact", "acceptance", ""} {
		if _, ok := delegationTerminalNotice(phase, "parent-1", "emp-a", "emp-b", "c", "g", "blocked"); ok {
			t.Errorf("phase %q must not notify", phase)
		}
	}
	if _, ok := delegationTerminalNotice("assigned", "", "emp-a", "emp-b", "c", "g", "blocked"); ok {
		t.Error("empty parent must not notify")
	}
	if _, ok := delegationTerminalNotice("assigned", "parent-1", "emp-a", "", "c", "g", "blocked"); ok {
		t.Error("missing parent owner must not notify")
	}
}

func TestDelegationTerminalNoticeSelfDelegation(t *testing.T) {
	for _, state := range []string{"blocked", "cancelled"} {
		if _, ok := delegationTerminalNotice("assigned", "parent-1", "emp-a", "emp-a", "c", "g", state); ok {
			t.Errorf("same owner must not be notified of %q", state)
		}
	}
}

func TestDelegationTerminalNoticeClipsGoal(t *testing.T) {
	goal := strings.Repeat("目标", 100)
	body, ok := delegationTerminalNotice("assigned", "p", "emp-a", "emp-b", "c", goal, "blocked")
	if !ok || !utf8.ValidString(body) {
		t.Fatalf("ok=%t valid=%t", ok, utf8.ValidString(body))
	}
	clipped := clipDelegationText(goal, delegationGoalLimit)
	if len(clipped) > delegationGoalLimit || !strings.Contains(body, clipped) || strings.Contains(body, goal) {
		t.Fatalf("goal not clipped to %d bytes: clipped=%d", delegationGoalLimit, len(clipped))
	}
}
