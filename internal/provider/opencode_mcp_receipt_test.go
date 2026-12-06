package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenCodeToolReplyFlagsMCPReceiptFailures(t *testing.T) {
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

			bridge := &openCodeTools{
				token:   "test-token",
				names:   map[string]bool{tc.tool: true},
				limit:   1,
				replies: map[string]openCodeToolReply{},
				handler: func(name, _ string, args json.RawMessage) (json.RawMessage, bool) {
					if name != tc.tool || string(args) != `{"count":"two"}` {
						t.Fatalf("unexpected handler call: %s %s", name, args)
					}
					return json.RawMessage(raw), false
				},
			}
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{"count":"two"}}}`, tc.tool)
			request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
			request.Header.Set("Authorization", "Bearer test-token")
			recorder := httptest.NewRecorder()
			bridge.ServeHTTP(recorder, request)
			var reply struct {
				Result struct {
					IsError *bool
					Content []struct{ Text string }
				}
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if len(reply.Result.Content) != 1 || reply.Result.Content[0].Text != raw {
				t.Errorf("want complete receipt %s, got %s", raw, recorder.Body)
			}
			if reply.Result.IsError == nil || *reply.Result.IsError != tc.failed {
				t.Errorf("want isError=%t, got %s", tc.failed, recorder.Body)
			}
		})
	}
}
