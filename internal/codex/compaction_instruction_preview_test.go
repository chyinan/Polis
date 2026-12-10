package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCompactionRecoveryPreviewKeepsOutcomeBeforeLongOperatorInstruction(t *testing.T) {
	const instructionID = "0123456789abcdef0123456789abcdef"
	const detail = "Review and reply with instruction_reply before submitting."
	instruction := `{"operator_instructions":[{"id":"` + instructionID + `","content":"` + strings.Repeat("令", 1600) + `","created_at":"2026-12-09T10:00:00Z"}]`
	cases := []struct {
		name, tool, callID, result, status string
		want                               []string
	}{
		{
			name:   "task_submit_instruction_pending",
			tool:   "task_submit",
			callID: "call-submit",
			result: instruction + `,"error":"INSTRUCTION_PENDING","detail":"` + detail + `"}`,
			status: "returned an error",
			want:   []string{"INSTRUCTION_PENDING", detail},
		},
		{
			name:   "repository_read_data",
			tool:   "repository_read",
			callID: "call-read",
			result: instruction + `,"data":"module polis"}`,
			status: "returned",
			want:   []string{"module polis"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recovery, err := NewCompactionRecovery(t.TempDir(), "task-test")
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			client := &Client{}
			opts := TurnOptions{
				CompactionState: func(context.Context) (json.RawMessage, error) {
					return json.RawMessage(`{"checkpoint":"saved"}`), nil
				},
			}
			if !json.Valid([]byte(tc.result)) {
				t.Fatal("test input is not valid JSON")
			}
			result := recovery.afterTool(ctx, client, opts, tc.tool, tc.callID, []byte(tc.result))
			if !bytes.Equal(result, []byte(tc.result)) {
				t.Fatalf("%s result returned to the model was changed", tc.tool)
			}

			recovery.pending = true
			recovery.synchronous = true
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
			if last.Tool != tc.tool || last.CallID != tc.callID || last.Status != tc.status {
				t.Fatalf("recovery did not identify the original %s call: %+v", tc.tool, last)
			}
			for _, want := range tc.want {
				if !strings.Contains(last.ResultPreview, want) {
					t.Errorf("result_preview is missing %q", want)
				}
			}
			if n := len([]rune(last.ResultPreview)); n > 1501 {
				t.Errorf("result_preview has %d runes, want at most 1501", n)
			}
			if !strings.Contains(last.ResultPreview, instructionID) {
				t.Error("result_preview lost the operator instruction id")
			}
		})
	}
}
