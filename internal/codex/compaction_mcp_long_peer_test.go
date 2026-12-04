package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryKeepsMCPJobWithLongInlinePeerChange(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const messageID = "abcdef0123456789abcdef0123456789"
	const callID = "call-184"

	recovery, err := NewCompactionRecovery(t.TempDir(), receiptID)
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
	peer := `{"id":"` + messageID + `","sender":"emp-review","body":"Review totals. ` +
		strings.Repeat("x", 1800) + `","changes_requirements":true}`
	reply := []byte(`{ "data":{"id":"` + receiptID +
		`","outcome":"completed","resultJson":{"job_id":"job-184","state":"running"}}, "peer_message":` + peer + ` }`)
	if got := recovery.afterTool(ctx, client, opts, "mcp_call", callID, reply); !bytes.Equal(got, reply) {
		t.Fatal("immediate MCP response changed")
	}

	recovery.pending = true
	read := recovery.afterTool(ctx, client, opts, "work_current", "read-1", []byte(`{"data":{}}`))
	var response struct {
		Recovery struct {
			Last recoveryAction `json:"last_tool_before_this_read"`
		} `json:"compaction_recovery"`
	}
	if err := json.Unmarshal(read, &response); err != nil {
		t.Fatal(err)
	}
	last := response.Recovery.Last
	if last.Tool != "mcp_call" || last.CallID != callID || last.ReceiptID != receiptID {
		t.Fatalf("recovery did not identify the original MCP call: %+v", last)
	}
	for _, want := range []string{
		`"outcome":"completed"`, `"job_id":"job-184"`, `"state":"running"`,
		`"peer_message":{`, `"id":"` + messageID + `"`, `"sender":"emp-review"`,
		`"changes_requirements":true`, `"body":"Review totals. `,
	} {
		if !strings.Contains(last.ResultPreview, want) {
			t.Errorf("recovery preview is missing %s", want)
		}
	}
	if utf8.RuneCountInString(last.ResultPreview) != 1501 || !strings.HasSuffix(last.ResultPreview, "…") {
		t.Error("long preview must contain 1500 code points followed by an ellipsis")
	}
}
