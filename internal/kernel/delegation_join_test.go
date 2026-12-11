package kernel

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"polis/internal/core"
)

func TestOpenDelegationsFiltersFinishedChildren(t *testing.T) {
	records := []delegationRecord{
		{TaskID: "t-5", State: "working"},
		{TaskID: "t-1", State: "candidate"},
		{TaskID: "t-2", State: "completed"},
		{TaskID: "t-3", State: "cancelled"},
		{TaskID: "t-4", State: "ready"},
		{TaskID: "t-6", State: "blocked"},
	}
	got := openDelegations(records)
	want := []string{"t-4", "t-5", "t-6"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("openDelegations = %v, want %v", got, want)
	}
}

func TestOpenDelegationsEmptyInput(t *testing.T) {
	if got := openDelegations(nil); len(got) != 0 {
		t.Fatalf("nil input = %v, want empty", got)
	}
	done := []delegationRecord{{TaskID: "a", State: "candidate"}, {TaskID: "b", State: "cancelled"}}
	if got := openDelegations(done); len(got) != 0 {
		t.Fatalf("finished children = %v, want empty", got)
	}
}

func TestDelegationCancelled(t *testing.T) {
	if !delegationCancelled("cancelled") {
		t.Fatal("cancelled must be treated as withdrawn")
	}
	for _, s := range []string{"ready", "working", "blocked", "candidate", "completed", ""} {
		if delegationCancelled(s) {
			t.Fatalf("state %q must not be withdrawn", s)
		}
	}
}

func TestDelegationJoinConflictNamesOpenChildren(t *testing.T) {
	err := delegationJoinConflict([]string{"t-4", "t-5"})
	if !errors.Is(err, core.Conflict) {
		t.Fatalf("join conflict = %v, want core.Conflict", err)
	}
	var policy peerToolError
	if !errors.As(err, &policy) {
		t.Fatalf("join conflict %T is not a peerToolError", err)
	}
	if policy.Code != core.Conflict {
		t.Fatalf("code = %v, want Conflict", policy.Code)
	}
	r := policy.Rejection
	if r.FailingField != "delegations" || r.TransactionOutcome != "not_started" {
		t.Fatalf("rejection = %+v", r)
	}
	if !strings.Contains(r.ActualCategory, "t-4,t-5") {
		t.Fatalf("actual category %q does not list open children", r.ActualCategory)
	}
}
