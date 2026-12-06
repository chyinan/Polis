package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryKeepsWorkspaceCheckShortFYIWithLongReport(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const messageID = "abcdef0123456789abcdef0123456789"
	const callID = "check-fyi"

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
	a, b := strings.Repeat("a", 400), strings.Repeat("b", 400)
	peer := `{"id":"` + messageID + `","sender":"emp-review","body":"收到"}`
	reply := []byte(`{"peer_message":` + peer +
		`,"receipt":{"tool":"workspace_check","id":"` + receiptID + `","status":"persisted"},` +
		`"data":{"status":"FAIL","reason_code":"required_text_missing","findings":[{"required_text":"` + a + `","feedback":"` + a + `"},{` +
		`"required_text":"` + b + `","feedback":"` + b + `"}]}}`)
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
		`"status":"FAIL"`, `"reason_code":"required_text_missing"`,
		`"peer_message":{"id":"` + messageID + `","sender":"emp-review"`,
		`"body":"收到"`,
	} {
		if !strings.Contains(last.ResultPreview, want) {
			t.Errorf("recovery preview is missing %s", want)
		}
	}
	if strings.Contains(last.ResultPreview, `"changes_requirements":true`) {
		t.Error("FYI was marked as a requirements change")
	}
	if utf8.RuneCountInString(last.ResultPreview) != 1501 || !strings.HasSuffix(last.ResultPreview, "…") {
		t.Error("long preview must contain 1500 code points followed by an ellipsis")
	}
}
