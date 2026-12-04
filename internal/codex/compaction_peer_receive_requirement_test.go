package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryPreservesRequirementFlagForLongPeerReceive(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const callID = "receive-1"
	const bodyStart = "Review totals."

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
	body := bodyStart + strings.Repeat("A", 1800-len(bodyStart))
	message := `{"id":"` + receiptID + `","sender":"emp-review","body":"` + body + `","changes_requirements":true}`
	received := []byte(`{"receipt":{"tool":"peer_receive","id":"` + receiptID + `","status":"acknowledged"},"data":` + message + `}`)
	result := recovery.afterTool(ctx, client, opts, "peer_receive", callID, received)
	if !bytes.Equal(result, received) {
		t.Fatal("peer_receive did not return the original receipt and message")
	}

	recovery.pending = true
	result = recovery.afterTool(ctx, client, opts, "work_current", "read-1", []byte(`{"data":{}}`))
	var response struct {
		Recovery struct {
			Last recoveryAction `json:"last_tool_before_this_read"`
		} `json:"compaction_recovery"`
	}
	if err := json.Unmarshal(result, &response); err != nil {
		t.Fatal(err)
	}
	last := response.Recovery.Last
	if last.Tool != "peer_receive" || last.CallID != callID || last.ReceiptID != receiptID {
		t.Fatalf("recovery did not identify the original peer_receive call: %+v", last)
	}
	if utf8.RuneCountInString(last.ResultPreview) > 1501 || !strings.HasSuffix(last.ResultPreview, "…") {
		t.Error("peer_receive result_preview did not follow the truncation limit")
	}
	for _, want := range []string{`"id":"` + receiptID + `"`, `"sender":"emp-review"`, `"body":"` + bodyStart, `"changes_requirements":true`} {
		if !strings.Contains(last.ResultPreview, want) {
			t.Errorf("peer_receive result_preview is missing %s", want)
		}
	}
}
