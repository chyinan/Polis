package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

func TestCompactionRecoveryRetainsSnapshotAfterMCPExecutionFailure(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const callID = "mcp-call-1"
	const records = `{"task":{"id":"0123456789abcdef0123456789abcdef"}}`
	const currentData = `{"state":"working"}`
	current := []byte(`{"data":` + currentData + `}`)

	for _, tc := range []struct {
		outcome string
		details string
	}{
		{"failed", `"code":"MCP_TOOL_ERROR","resultJson":{"isError":true}`},
		{"timeout", `"code":"TIMEOUT","errorJson":{"reason":"execution deadline exceeded"}`},
		{"completed", `"resultJson":{"isError":false}`},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			recovery, err := NewCompactionRecovery(t.TempDir(), receiptID)
			if err != nil {
				t.Fatal(err)
			}
			recovery.pending = true
			recovery.synchronous = false
			ctx := context.Background()
			client := &Client{}
			snapshotReads := 0
			opts := TurnOptions{
				CompactionState: func(context.Context) (json.RawMessage, error) {
					snapshotReads++
					return json.RawMessage(records), nil
				},
			}

			receiptData := `{"id":"` + receiptID + `","outcome":"` + tc.outcome + `",` + tc.details + `}`
			receipt := []byte(`{"data":` + receiptData + `}`)
			result := recovery.afterTool(ctx, client, opts, "mcp_call", callID, receipt)
			wantData := receiptData
			if tc.outcome != "completed" {
				if !bytes.Equal(result, receipt) || snapshotReads != 0 {
					t.Fatalf("failed MCP call delivered recovery early: response = %s, snapshot reads = %d", result, snapshotReads)
				}
				result = recovery.afterTool(ctx, client, opts, "work_current", "read-1", current)
				wantData = currentData
			}

			var response struct {
				Data     json.RawMessage `json:"data"`
				Recovery struct {
					Records json.RawMessage `json:"polis_records"`
					Last    recoveryAction  `json:"last_tool_before_this_read"`
				} `json:"compaction_recovery"`
			}
			if err := json.Unmarshal(result, &response); err != nil {
				t.Fatal(err)
			}
			if string(response.Data) != wantData || string(response.Recovery.Records) != records || snapshotReads != 1 {
				t.Fatalf("unexpected recovery delivery: response = %s, snapshot reads = %d", result, snapshotReads)
			}
			if tc.outcome != "completed" {
				last := response.Recovery.Last
				if last.Tool != "mcp_call" || last.CallID != callID || last.ReceiptID != receiptID || last.Status != "returned an error" {
					t.Fatalf("unexpected last tool in recovery: %+v", last)
				}
			}
			if result := recovery.afterTool(ctx, client, opts, "work_current", "read-2", current); !bytes.Equal(result, current) || snapshotReads != 1 {
				t.Fatalf("recovery delivered again: response = %s, snapshot reads = %d", result, snapshotReads)
			}
		})
	}
}
