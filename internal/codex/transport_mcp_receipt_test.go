package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"polis/internal/runner"
)

func TestNativeToolReplyFlagsMCPReceiptFailures(t *testing.T) {
	for _, tc := range []struct {
		name, tool, outcome, topError string
		failed                        bool
	}{
		{"denied", "mcp_call", "denied", "", true},
		{"failed", "mcp_call", "failed", "", true},
		{"timeout", "mcp_call", "timeout", "", true},
		{"completed", "mcp_call", "completed", "", false},
		{"top_level_error", "mcp_call", "completed", "tool error", true},
		{"ordinary_tool", "workspace_read", "denied", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"data":{"id":"0123456789abcdef0123456789abcdef","outcome":%q,"code":"ARGUMENTS_SCHEMA_VIOLATION","errorJson":{"path":"$.count","reason":"type mismatch"}}}`, tc.outcome)
			if tc.topError != "" {
				raw = fmt.Sprintf(`{"error":%q,%s`, tc.topError, raw[1:])
			}

			log, err := os.Create(filepath.Join(t.TempDir(), "protocol.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			incoming := make(chan Message, 2)
			var reply json.RawMessage
			write := toolReplayTestWriter(func(raw []byte) {
				var msg Message
				if err := json.Unmarshal(raw, &msg); err != nil {
					t.Fatal(err)
				}
				switch {
				case msg.Method == "turn/start":
					incoming <- Message{ID: msg.ID, Result: json.RawMessage(`{"turn":{"id":"turn"}}`)}
					incoming <- Message{ID: json.RawMessage("99"), Method: "item/tool/call", Params: json.RawMessage(fmt.Sprintf(
						`{"threadId":"thread","turnId":"turn","callId":"call","tool":%q,"arguments":{"count":"two"}}`, "polis_"+tc.tool))}
				case string(msg.ID) == "99":
					reply = msg.Result
					incoming <- Message{Method: "turn/completed", Params: json.RawMessage(
						`{"threadId":"thread","turn":{"id":"turn","status":"completed"}}`)}
				default:
					t.Fatalf("unexpected outgoing RPC: %s", raw)
				}
			})
			client := &Client{process: &runner.Process{In: write}, log: log, incoming: incoming}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err = client.TurnWithOptions(ctx, "thread", "medium", "call tool", TurnOptions{ToolCallLimit: 1},
				func(name, _ string, args json.RawMessage) (json.RawMessage, bool) {
					if name != tc.tool || string(args) != `{"count":"two"}` {
						t.Fatalf("unexpected handler call: %s %s", name, args)
					}
					return json.RawMessage(raw), false
				})
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Success      *bool
				ContentItems []struct{ Text string }
			}
			if err := json.Unmarshal(reply, &result); err != nil {
				t.Fatal(err)
			}
			if len(result.ContentItems) != 1 || result.ContentItems[0].Text != raw {
				t.Errorf("want complete receipt %s, got %s", raw, reply)
			}
			if result.Success == nil || *result.Success != !tc.failed {
				t.Errorf("want success=%t, got %s", !tc.failed, reply)
			}
		})
	}
}
