package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryPreservesWorkspaceCheckWithLongPeerChange(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const messageID = "abcdef0123456789abcdef0123456789"
	const callID = "check-1"

	for _, tc := range []struct {
		name string
		note string
	}{
		{name: "without_operator_instruction"},
		{
			name: "with_operator_instruction",
			note: `"operator_instructions":[{"id":"11111111111111111111111111111111","content":"Continue validation."}],`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			peer := `{"id":"` + messageID + `","sender":"emp-review","body":"重算合计。` +
				strings.Repeat("x", 1800) + `","changes_requirements":true}`
			reply := []byte(`{` + tc.note + `"peer_message":` + peer +
				`,"receipt":{"tool":"workspace_check","id":"` + receiptID + `","status":"persisted"},` +
				`"data":{"status":"FAIL","reason_code":"required_text_missing","findings":[{"required_text":"handover-summary"}]}}`)
			if got := recovery.afterTool(ctx, client, opts, "workspace_check", callID, reply); !bytes.Equal(got, reply) {
				t.Fatal("immediate workspace_check response changed")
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
			if last.Tool != "workspace_check" || last.CallID != callID || last.ReceiptID != receiptID {
				t.Fatalf("recovery did not identify the original workspace_check call: %+v", last)
			}
			for _, want := range []string{
				`"status":"FAIL"`, `"reason_code":"required_text_missing"`, `"required_text":"handover-summary"`,
				`"peer_message":{`, `"id":"` + messageID + `"`, `"sender":"emp-review"`,
				`"changes_requirements":true`, `"body":"重算合计。`,
			} {
				if !strings.Contains(last.ResultPreview, want) {
					t.Errorf("recovery preview is missing %s", want)
				}
			}
			if utf8.RuneCountInString(last.ResultPreview) != 1501 || !strings.HasSuffix(last.ResultPreview, "…") {
				t.Error("long preview must contain 1500 code points followed by an ellipsis")
			}
		})
	}
}
