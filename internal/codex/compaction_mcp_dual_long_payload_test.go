package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryKeepsMCPOutcomeWithLongResultAndLongPeerBody(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		want  string
	}{
		{name: "omitted", want: "false"},
		{name: "explicit_true", field: `,"changes_requirements":true`, want: "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			resultBody := strings.Repeat("结", 2000)
			peerBody := strings.Repeat("信", 2000)
			reply := []byte(`{"data":{"id":"receipt-184","outcome":"completed","code":"OK","resultJson":{"text":"` +
				resultBody + `"}},"peer_message":{"id":"message-201","sender":"emp-review","body":"` +
				peerBody + `"` + tc.field + `}}`)
			if got := recovery.afterTool(ctx, client, opts, "mcp_call", "call-1", bytes.Clone(reply)); !bytes.Equal(got, reply) {
				t.Fatal("mcp_call reply changed")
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
			preview := response.Recovery.Last.ResultPreview
			if utf8.RuneCountInString(strings.TrimSuffix(preview, "…")) > 1500 {
				t.Fatal("result_preview exceeds the 1500-code-point limit")
			}
			for _, want := range []string{
				`"changes_requirements":` + tc.want,
				`"id":"receipt-184"`,
				`"outcome":"completed"`,
				`"code":"OK"`,
				`"id":"message-201"`,
				`"sender":"emp-review"`,
				`"body":"信`,
				`"resultJson":{"text":"结`,
			} {
				if !strings.Contains(preview, want) {
					t.Fatalf("mcp_call result_preview is missing %s", want)
				}
			}
		})
	}
}
