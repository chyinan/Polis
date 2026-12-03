package codex

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCompactionRecoveryPreservesMCPErrorDetail(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const callID = "mcp-call-1"
	const detail = `{"path":"$.x","reason":"invalid type","message":"$.x must be a string"}`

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
	receipt := []byte(`{"data":{"id":"` + receiptID + `","outcome":"denied","code":"ARGUMENTS_SCHEMA_VIOLATION","errorJson":` + detail + `}}`)
	recovery.afterTool(ctx, client, opts, "mcp_call", callID, receipt)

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
	if last.Tool != "mcp_call" || last.CallID != callID || last.ReceiptID != receiptID {
		t.Fatalf("recovery did not identify the original MCP call: %+v", last)
	}
	var preview struct {
		ErrorJSON json.RawMessage `json:"errorJson"`
	}
	if err := json.Unmarshal([]byte(last.ResultPreview), &preview); err != nil {
		t.Fatal(err)
	}
	if string(preview.ErrorJSON) != detail {
		t.Fatalf("result_preview errorJson = %s, want %s (preview: %s)", preview.ErrorJSON, detail, last.ResultPreview)
	}
}
