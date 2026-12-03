package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"polis/internal/runner"
)

func TestToolReplayAtBusinessLimit(t *testing.T) {
	for _, name := range []string{"replay_completes", "new_call_rejected"} {
		t.Run(name, func(t *testing.T) {
			log, err := os.Create(filepath.Join(t.TempDir(), "protocol.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()

			incoming := make(chan Message, 2)
			toolCall := func(id, callID string) Message {
				return Message{ID: json.RawMessage(id), Method: "item/tool/call", Params: json.RawMessage(fmt.Sprintf(
					`{"threadId":"thread","turnId":"turn","callId":%q,"tool":"polis_workspace_read","arguments":{}}`, callID))}
			}
			var firstResult json.RawMessage
			replayed := false
			write := toolReplayTestWriter(func(raw []byte) {
				var msg Message
				if err := json.Unmarshal(raw, &msg); err != nil {
					t.Fatal(err)
				}
				switch {
				case msg.Method == "turn/start":
					incoming <- Message{ID: msg.ID, Result: json.RawMessage(`{"turn":{"id":"turn"}}`)}
					incoming <- toolCall("99", "first")
				case string(msg.ID) == "99":
					want := `{"contentItems":[{"text":"{\"data\":\"cached\"}","type":"inputText"}],"success":true}`
					if string(msg.Result) != want {
						t.Fatalf("initial tool result = %s, want %s", msg.Result, want)
					}
					firstResult = msg.Result
					if name == "new_call_rejected" {
						incoming <- toolCall("100", "second")
						return
					}
					incoming <- Message{Method: "error", Params: json.RawMessage(
						`{"error":{"codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":null}}},"willRetry":true,"threadId":"thread","turnId":"turn"}`)}
					incoming <- toolCall("100", "first")
				case string(msg.ID) == "100" && name == "replay_completes":
					if !bytes.Equal(msg.Result, firstResult) {
						t.Fatalf("replay result = %s, want cached result %s", msg.Result, firstResult)
					}
					replayed = true
					incoming <- Message{Method: "turn/completed", Params: json.RawMessage(
						`{"threadId":"thread","turn":{"id":"turn","status":"completed"}}`)}
				default:
					t.Fatalf("unexpected outgoing RPC: %s", raw)
				}
			})
			client := &Client{process: &runner.Process{In: write}, log: log, incoming: incoming}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			calls := 0
			result, err := client.TurnWithOptions(ctx, "thread", "medium", "read workspace", TurnOptions{ToolCallLimit: 1},
				func(name, id string, args json.RawMessage) (json.RawMessage, bool) {
					calls++
					if name != "workspace_read" || id != "first" || string(args) != "{}" {
						t.Fatalf("unexpected handler invocation: %s %s %s", name, id, args)
					}
					return json.RawMessage(`{"data":"cached"}`), false
				})
			if calls != 1 {
				t.Fatalf("handler executed %d times, want 1", calls)
			}
			if name == "new_call_rejected" {
				if err == nil || !strings.Contains(err.Error(), "business tool-call limit exhausted: used=1 limit=1") {
					t.Fatalf("second call error = %v, want business tool-call limit exhaustion", err)
				}
				return
			}
			if err != nil || !replayed || result.State != "completed" || !result.ReconnectRecovered {
				t.Fatalf("replay at business limit: err=%v responseReceived=%t state=%s recovered=%t",
					err, replayed, result.State, result.ReconnectRecovered)
			}
		})
	}
}

type toolReplayTestWriter func([]byte)

func (w toolReplayTestWriter) Write(raw []byte) (int, error) {
	w(raw)
	return len(raw), nil
}

func (w toolReplayTestWriter) Close() error { return nil }
