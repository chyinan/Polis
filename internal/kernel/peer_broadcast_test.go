package kernel

import (
	"errors"
	"reflect"
	"testing"

	"polis/internal/core"
)

func owners(cs []peerCandidate) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.owner)
	}
	return out
}

func broadcastFixture() []peerCandidate {
	return []peerCandidate{
		{task: "t-sender", owner: "emp-sender", state: "working", mission: "m1"},
		{task: "t-c", owner: "emp-c", state: "working", mission: "m1"},
		{task: "t-a", owner: "emp-a", state: "ready", mission: "m1"},
		{task: "t-b", owner: "emp-b", state: "working", mission: "m1"},
	}
}

func TestResolvePeerRecipientsBroadcastReachesAllTeammates(t *testing.T) {
	got, err := resolvePeerRecipients(broadcastFixture(), "emp-sender", "*", false)
	if err != nil {
		t.Fatalf("broadcast failed: %v", err)
	}
	if want := []string{"emp-a", "emp-b", "emp-c"}; !reflect.DeepEqual(owners(got), want) {
		t.Fatalf("recipients = %v, want %v", owners(got), want)
	}
}

func TestResolvePeerRecipientsBroadcastDeduplicatesOwners(t *testing.T) {
	cs := append(broadcastFixture(), peerCandidate{task: "t-a2", owner: "emp-a", state: "working", mission: "m1"})
	got, err := resolvePeerRecipients(cs, "emp-sender", "*", false)
	if err != nil {
		t.Fatalf("broadcast failed: %v", err)
	}
	if len(got) != 3 || got[0].task != "t-a" {
		t.Fatalf("expected one preferred task per teammate, got %+v", got)
	}
}

func TestResolvePeerRecipientsEmptyRecipientAmbiguous(t *testing.T) {
	if _, err := resolvePeerRecipients(broadcastFixture(), "emp-sender", "", false); !errors.Is(err, core.Malformed) {
		t.Fatalf("err = %v, want Malformed", err)
	}
	single := []peerCandidate{{task: "t-sender", owner: "emp-sender", state: "working"}, {task: "t-a", owner: "emp-a", state: "ready"}}
	got, err := resolvePeerRecipients(single, "emp-sender", "", false)
	if err != nil || len(got) != 1 || got[0].owner != "emp-a" {
		t.Fatalf("single teammate should be selected, got %+v err %v", got, err)
	}
}

func TestResolvePeerRecipientsNamedRecipient(t *testing.T) {
	got, err := resolvePeerRecipients(broadcastFixture(), "emp-sender", "emp-b", false)
	if err != nil || len(got) != 1 || got[0].task != "t-b" {
		t.Fatalf("got %+v err %v", got, err)
	}
	if _, err = resolvePeerRecipients(broadcastFixture(), "emp-sender", "emp-sender", false); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("sending to self err = %v, want OutOfScope", err)
	}
	if _, err = resolvePeerRecipients(broadcastFixture(), "emp-sender", "emp-missing", false); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("unknown recipient err = %v, want OutOfScope", err)
	}
}

func TestResolvePeerRecipientsBroadcastRequirementsSkipsInactive(t *testing.T) {
	cs := append(broadcastFixture(), peerCandidate{task: "t-d", owner: "emp-d", state: "done", mission: "m1"})
	got, err := resolvePeerRecipients(cs, "emp-sender", "*", true)
	if err != nil {
		t.Fatalf("broadcast failed: %v", err)
	}
	if want := []string{"emp-a", "emp-b", "emp-c"}; !reflect.DeepEqual(owners(got), want) {
		t.Fatalf("recipients = %v, want %v", owners(got), want)
	}
	if _, err = resolvePeerRecipients(cs, "emp-sender", "emp-d", true); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("requirement change to inactive teammate err = %v, want OutOfScope", err)
	}
	if got, err = resolvePeerRecipients(cs, "emp-sender", "emp-d", false); err != nil || len(got) != 1 {
		t.Fatalf("plain message to inactive teammate should still work, got %+v err %v", got, err)
	}
}

func TestResolvePeerRecipientsNoTeammates(t *testing.T) {
	alone := []peerCandidate{{task: "t-sender", owner: "emp-sender", state: "working"}}
	for _, recipient := range []string{"", "*", "emp-a"} {
		if _, err := resolvePeerRecipients(alone, "emp-sender", recipient, false); !errors.Is(err, core.OutOfScope) {
			t.Fatalf("recipient %q err = %v, want OutOfScope", recipient, err)
		}
	}
	if _, err := resolvePeerRecipients(nil, "emp-sender", "*", false); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("nil candidates err = %v, want OutOfScope", err)
	}
}
