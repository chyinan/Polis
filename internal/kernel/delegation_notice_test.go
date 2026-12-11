package kernel

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDelegationCompletionNoticeForAssignedChild(t *testing.T) {
	body, ok := delegationCompletionNotice("assigned", "parent-1", "emp-frontend", "emp-backend", "child-9", "实现登录页")
	if !ok {
		t.Fatal("assigned child with a different parent owner must notify")
	}
	for _, want := range []string{"child-9", "实现登录页", "delegations"} {
		if !strings.Contains(body, want) {
			t.Errorf("body %q missing %q", body, want)
		}
	}
}

func TestDelegationCompletionNoticeSkipsNonDelegated(t *testing.T) {
	for _, phase := range []string{"plan", "review", "work", "revision", "impact", "acceptance", ""} {
		if _, ok := delegationCompletionNotice(phase, "parent-1", "emp-a", "emp-b", "c", "g"); ok {
			t.Errorf("phase %q must not notify", phase)
		}
	}
	if _, ok := delegationCompletionNotice("assigned", "", "emp-a", "emp-b", "c", "g"); ok {
		t.Error("empty parent must not notify")
	}
	if _, ok := delegationCompletionNotice("assigned", "parent-1", "emp-a", "emp-a", "c", "g"); ok {
		t.Error("same owner must not notify")
	}
	if _, ok := delegationCompletionNotice("assigned", "parent-1", "emp-a", "", "c", "g"); ok {
		t.Error("missing parent owner must not notify")
	}
}

func TestDelegationCompletionNoticeClipsUTF8Goal(t *testing.T) {
	goal := strings.Repeat("目标", 100)
	body, ok := delegationCompletionNotice("assigned", "p", "emp-a", "emp-b", "c", goal)
	if !ok || !utf8.ValidString(body) {
		t.Fatalf("ok=%t valid=%t", ok, utf8.ValidString(body))
	}
	clipped := clipDelegationText(goal, delegationGoalLimit)
	if len(clipped) > delegationGoalLimit || !strings.Contains(body, clipped) || strings.Contains(body, goal) {
		t.Fatalf("goal not clipped to %d bytes: clipped=%d", delegationGoalLimit, len(clipped))
	}
}
