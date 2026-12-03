package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"polis/internal/core"
)

func TestStreamableHTTPToolCallSkipsLogNotification(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response string
	}{
		{"result", `"result":{"content":[{"type":"text","text":"hello"}],"isError":false}`},
		{"error", `"error":{"code":-32603,"message":"echo failed"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID     json.RawMessage
					Method string
					Params struct {
						Name      string
						Arguments struct{ Text string }
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				switch req.Method {
				case "initialize":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"test","version":"1"}}}`, req.ID)
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/call":
					calls.Add(1)
					if req.Params.Name != "echo" || req.Params.Arguments.Text != "hello" {
						http.Error(w, "unexpected tool or arguments", http.StatusBadRequest)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{\"level\":\"info\",\"data\":\"echo started\"}}\n\n")
					fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,%s}\n\n", req.ID, tc.response)
				default:
					http.Error(w, "unexpected method", http.StatusBadRequest)
				}
			}))
			defer server.Close()

			result, err := CallStreamableHTTPMCPTool(context.Background(), server.URL, "echo", json.RawMessage(`{"text":"hello"}`))
			if got := calls.Load(); got != 1 {
				t.Errorf("tools/call requests = %d, want 1", got)
			}
			if tc.name == "error" {
				if !errors.Is(err, core.Denied) {
					t.Fatalf("error = %v, want %v", err, core.Denied)
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
			var payload struct {
				Content []struct{ Text string }
			}
			if err := json.Unmarshal(result.Result, &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload.Content) != 1 || payload.Content[0].Text != "hello" {
				t.Errorf("content = %s, want one text item with hello", result.Result)
			}
			if result.IsError || result.ToolsCalled != 1 {
				t.Errorf("IsError = %v, ToolsCalled = %d, want false and 1", result.IsError, result.ToolsCalled)
			}
		})
	}
}
