package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactionRecoveryPreservesInlinePeerChangeOnMCPCall(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const messageID = "abcdef0123456789abcdef0123456789"
	const callID = "call-184"
	const peer = `{"id":"` + messageID + `","sender":"emp-review","changes_requirements":true,"body":"Recheck the revised total."}`

	for _, name := range []string{"short", "long"} {
		t.Run(name, func(t *testing.T) {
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
			result := `"job_id":"job-184"`
			if name == "long" {
				result += `,"log":"` + strings.Repeat("x", 1800) + `"`
			}
			reply := []byte(`{ "data":{"id":"` + receiptID + `","outcome":"completed","resultJson":{` + result + `}}, "peer_message":` + peer + ` }`)
			if got := recovery.afterTool(ctx, client, opts, "mcp_call", callID, reply); !bytes.Equal(got, reply) {
				t.Fatal("immediate MCP response changed")
			}

			recovery.pending = true
			read := recovery.afterTool(ctx, client, opts, "work_current", "read-1", []byte(`{"data":{}}`))
			var response struct {
				Recovery struct {
					Last struct {
						Tool          string `json:"tool"`
						CallID        string `json:"call_id"`
						ReceiptID     string `json:"receipt_id"`
						ResultPreview string `json:"result_preview"`
					} `json:"last_tool_before_this_read"`
				} `json:"compaction_recovery"`
			}
			if err := json.Unmarshal(read, &response); err != nil {
				t.Fatal(err)
			}
			last := response.Recovery.Last
			if last.Tool != "mcp_call" || last.CallID != callID || last.ReceiptID != receiptID {
				t.Fatalf("recovery did not identify the original MCP call: %+v", last)
			}
			if name == "long" {
				if utf8.RuneCountInString(last.ResultPreview) != 1501 || !strings.HasSuffix(last.ResultPreview, "…") {
					t.Fatal("long preview must contain 1500 code points followed by an ellipsis")
				}
				for _, want := range []string{`"peer_message":{`, `"id":"` + messageID + `"`, `"sender":"emp-review"`, `"changes_requirements":true`, `"body":"Recheck the revised total."`} {
					if !strings.Contains(last.ResultPreview, want) {
						t.Errorf("long recovery preview is missing %s", want)
					}
				}
				return
			}

			var preview struct {
				Outcome string `json:"outcome"`
				Result  struct {
					JobID string `json:"job_id"`
				} `json:"resultJson"`
				PeerMessage *struct {
					ID                  string `json:"id"`
					Sender              string `json:"sender"`
					ChangesRequirements bool   `json:"changes_requirements"`
					Body                string `json:"body"`
				} `json:"peer_message"`
			}
			if err := json.Unmarshal([]byte(last.ResultPreview), &preview); err != nil {
				t.Fatal(err)
			}
			if preview.Outcome != "completed" || preview.Result.JobID != "job-184" {
				t.Fatalf("unexpected MCP result in recovery preview: %s", last.ResultPreview)
			}
			message := preview.PeerMessage
			if message == nil || message.ID != messageID || message.Sender != "emp-review" ||
				!message.ChangesRequirements || message.Body != "Recheck the revised total." {
				t.Fatalf("short recovery preview is missing the delivered peer change: %s", last.ResultPreview)
			}
		})
	}
}
