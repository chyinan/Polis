package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenCodeToolsRejectsNonObjectArgumentsBeforeDispatch(t *testing.T) {
	for _, arguments := range []string{"[]", "null", "true", "1", `"text"`} {
		t.Run(arguments, func(t *testing.T) {
			var received []string
			bridge := &openCodeTools{
				token:   "test-token",
				names:   map[string]bool{"example": true},
				limit:   1,
				replies: map[string]openCodeToolReply{},
				handler: func(_, _ string, raw json.RawMessage) (json.RawMessage, bool) {
					received = append(received, string(raw))
					return json.RawMessage(`{"ok":true}`), true
				},
			}
			call := func(body string) map[string]json.RawMessage {
				t.Helper()
				recorder := httptest.NewRecorder()
				request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
				request.Header.Set("Authorization", "Bearer test-token")
				bridge.ServeHTTP(recorder, request)
				var reply map[string]json.RawMessage
				if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
					t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
				}
				return reply
			}

			rejected := call(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"example","arguments":` + arguments + `}}`)
			var invalidParams struct{ Code int }
			err := json.Unmarshal(rejected["error"], &invalidParams)
			if string(rejected["id"]) != "1" || err != nil || invalidParams.Code != -32602 || len(received) != 0 {
				t.Fatalf("want ID 1, error -32602, and no dispatch; got response %v and handler arguments %q", rejected, received)
			}

			accepted := call(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"example"}}`)
			var result struct {
				IsError *bool
			}
			err = json.Unmarshal(accepted["result"], &result)
			if string(accepted["id"]) != "2" || accepted["error"] != nil || err != nil || result.IsError == nil || *result.IsError {
				t.Fatalf("want successful response for ID 2; got %v", accepted)
			}
			if len(received) != 1 || received[0] != "{}" {
				t.Fatalf("want one dispatch with {}; got %q", received)
			}
		})
	}
}
