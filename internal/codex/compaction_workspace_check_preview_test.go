package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCompactionRecoveryKeepsWorkspaceCheckOutcomeWithLongOperatorNote(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const callID = "check-1"
	const report = `{"status":"FAIL","reason_code":"required_text_missing","findings":[{"required_text":"handover-summary"}]}`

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
	note := strings.Repeat("a", 1800)
	check := `{"operator_instructions":[{"id":"11111111111111111111111111111111","content":"` + note +
		`"}],"receipt":{"tool":"workspace_check","id":"` + receiptID + `","status":"persisted"},"data":` + report + `}`
	result := recovery.afterTool(ctx, client, opts, "workspace_check", callID, []byte(check))
	if !bytes.Equal(result, []byte(check)) {
		t.Fatal("workspace_check did not return the original instruction and report")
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
	if last.Tool != "workspace_check" || last.CallID != callID || last.ReceiptID != receiptID {
		t.Fatalf("recovery did not identify the original workspace_check call: %+v", last)
	}
	for _, want := range []string{`"status":"FAIL"`, `"reason_code":"required_text_missing"`, `"required_text":"handover-summary"`} {
		if !strings.Contains(last.ResultPreview, want) {
			t.Errorf("workspace_check result_preview is missing %s", want)
		}
	}
}
