// pattern: Imperative Shell
package codex

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPeerBackendToolsRemainExactElevenWithExplicitCheckpointKind(t *testing.T) {
	tools := PeerBackendTools()
	if len(tools) != 11 {
		t.Fatalf("peer backend tool surface has %d tools, want 11", len(tools))
	}
	raw, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	if !containsJSONField(raw, "tool-call") || !containsJSONField(raw, "kind") || !containsJSONField(raw, "progress") || !containsJSONField(raw, "qualified") {
		t.Fatalf("formal surface does not expose the explicit budget/checkpoint contract: %s", raw)
	}
}

func containsJSONField(raw []byte, value string) bool {
	return len(raw) > 0 && string(raw) != "" && bytes.Contains(raw, []byte(value))
}
