package kernel

import (
	"encoding/json"
	"testing"
)

func decodePeerReceiveData(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPeerReceiveDataReportsRemaining(t *testing.T) {
	msg := &MissionPeerMessage{ID: "m1", Sender: "emp-a", Body: "hello", ChangesRequirements: true}
	out := decodePeerReceiveData(t, peerReceiveData(msg, 2))
	if out["remaining"] != float64(2) {
		t.Fatalf("remaining: %v", out)
	}
	if out["id"] != "m1" || out["sender"] != "emp-a" || out["body"] != "hello" || out["changes_requirements"] != true {
		t.Fatalf("original fields lost: %v", out)
	}
	if _, ok := out["status"]; ok {
		t.Fatalf("unexpected status on a delivered message: %v", out)
	}
	last := decodePeerReceiveData(t, peerReceiveData(msg, 0))
	if v, ok := last["remaining"]; !ok || v != float64(0) {
		t.Fatalf("remaining must be explicit when zero: %v", last)
	}
}

func TestPeerReceiveDataEmptyStatus(t *testing.T) {
	out := decodePeerReceiveData(t, peerReceiveData(nil, 5))
	if out["status"] != "empty" || out["remaining"] != float64(0) {
		t.Fatalf("empty inbox: %v", out)
	}
	if _, ok := out["id"]; ok {
		t.Fatalf("empty result must not carry a message: %v", out)
	}
}

func TestPeerReceiveDataClampsNegative(t *testing.T) {
	out := decodePeerReceiveData(t, peerReceiveData(&MissionPeerMessage{ID: "m2"}, -1))
	if out["remaining"] != float64(0) {
		t.Fatalf("negative remaining not clamped: %v", out)
	}
}
