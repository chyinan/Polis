package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryKeepsDeferredSubmissionReasonWithLongPeerMessage(t *testing.T) {
	const messageID = "0123456789abcdef0123456789abcdef"
	const sender = "emp-review"
	const bodyStart = "Review total."
	const detail = "Review this change, update and validate your workspace as needed, then make a new submission."
	const callID = "submit-1"

	recovery, err := NewCompactionRecovery(t.TempDir(), "task-test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	client := &Client{}
	opts := TurnOptions{
		CompactionState: func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{}`), nil
		},
	}
	reply := []byte(`{"peer_message":{"id":"` + messageID + `","sender":"` + sender +
		`","body":"` + bodyStart + strings.Repeat("A", 1800) + `","changes_requirements":true},` +
		`"error":"PEER_CHANGE_PENDING","detail":"` + detail + `"}`)
	if result := recovery.afterTool(ctx, client, opts, "task_submit", callID, bytes.Clone(reply)); !bytes.Equal(result, reply) {
		t.Fatal("task_submit reply changed")
	}

	recovery.pending = true
	result := recovery.afterTool(ctx, client, opts, "work_current", "read-1", []byte(`{"data":{}}`))
	var response struct {
		Recovery struct {
			Last recoveryAction `json:"last_tool_before_this_read"`
		} `json:"compaction_recovery"`
	}
	if err := json.Unmarshal(result, &response); err != nil {
		t.Fatal(err)
	}
	last := response.Recovery.Last
	if last.Tool != "task_submit" || last.CallID != callID || last.Status != "returned an error" {
		t.Fatalf("unexpected recovered action: tool=%q call_id=%q status=%q", last.Tool, last.CallID, last.Status)
	}
	preview := last.ResultPreview
	if utf8.RuneCountInString(strings.TrimSuffix(preview, "…")) > 1500 {
		t.Fatal("result_preview exceeds the 1500-code-point limit")
	}
	for _, want := range []string{
		`"error":"PEER_CHANGE_PENDING"`,
		`"detail":"` + detail + `"`,
		`"id":"` + messageID + `"`,
		`"sender":"` + sender + `"`,
		`"changes_requirements":true`,
		`"body":"` + bodyStart,
	} {
		if !strings.Contains(preview, want) {
			t.Fatalf("task_submit result_preview is missing %s", want)
		}
	}
}
