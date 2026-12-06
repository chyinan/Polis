package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"polis/internal/core"
)

func TestStreamableHTTPToolCallRejectsMismatchedJSONResponseID(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response string
		wantErr  error
	}{
		{"mismatched", `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"old"}]}}`, core.Malformed},
		{"missing", `{"jsonrpc":"2.0","result":{}}`, core.Malformed},
		{"null", `{"jsonrpc":"2.0","id":null,"result":{}}`, core.Malformed},
		{"string", `{"jsonrpc":"2.0","id":"2","result":{}}`, core.Malformed},
		{"success", `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"current"}]}}`, nil},
		{"remote error", `{"jsonrpc":"2.0","id":2,"error":{"code":-32603,"message":"failed"}}`, core.Denied},
		{"uppercase only", `{"jsonrpc":"2.0","ID":2,"result":{"content":[{"type":"text","text":"old"}]}}`, core.Malformed},
		{"uppercase cannot override", `{"jsonrpc":"2.0","id":1,"ID":2,"result":{"content":[{"type":"text","text":"old"}]}}`, core.Malformed},
		{"fractional mismatch", `{"jsonrpc":"2.0","id":2.0000000000000001,"result":{}}`, core.Malformed},
		{"exponent success", `{"jsonrpc":"2.0","id":2e0,"result":{"content":[{"type":"text","text":"current"}]}}`, nil},
		{"exponent remote error", `{"jsonrpc":"2.0","id":2e0,"error":{"code":-32603,"message":"failed"}}`, core.Denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID     int    `json:"id"`
					Method string `json:"method"`
					Params struct {
						Name      string            `json:"name"`
						Arguments map[string]string `json:"arguments"`
					} `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch req.Method {
				case "initialize":
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","serverInfo":{"name":"test","version":"1"}}}`)
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/call":
					calls.Add(1)
					if req.ID != 2 || req.Params.Name != "echo" || req.Params.Arguments["text"] != "current" {
						t.Errorf("unexpected tools/call request: %+v", req)
						http.Error(w, "unexpected tool call", http.StatusBadRequest)
						return
					}
					_, _ = io.WriteString(w, tc.response)
				default:
					http.Error(w, "unexpected method", http.StatusBadRequest)
				}
			}))
			defer server.Close()

			result, err := CallStreamableHTTPMCPTool(context.Background(), server.URL, "echo", json.RawMessage(`{"text":"current"}`))
			if calls.Load() != 1 || result.ToolsCalled != 1 {
				t.Errorf("tool calls: server=%d result=%d, want one each", calls.Load(), result.ToolsCalled)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v (result = %s)", err, tc.wantErr, result.Result)
			}
			if tc.wantErr != nil {
				if len(result.Result) != 0 {
					t.Errorf("result = %s, want empty", result.Result)
				}
			} else if string(result.Result) != `{"content":[{"type":"text","text":"current"}]}` {
				t.Errorf("result = %s, want current text", result.Result)
			}
		})
	}
}
