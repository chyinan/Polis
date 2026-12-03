package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"polis/internal/core"
)

func TestQualifyStreamableHTTPMCPPropagatesResourceListFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		response string
		wantErr  error
	}{
		{"http_503", http.StatusServiceUnavailable, "", core.Denied},
		{"internal_error", http.StatusOK, `{"jsonrpc":"2.0","id":3,"error":{"code":-32603,"message":"internal error"}}`, core.Denied},
		{"wrong_id", http.StatusOK, `{"jsonrpc":"2.0","id":2,"error":{"code":-32601,"message":"method not found"}}`, core.Malformed},
		{"missing_error_message", http.StatusOK, `{"jsonrpc":"2.0","id":3,"error":{"code":-32601}}`, core.Malformed},
		{"result_and_error", http.StatusOK, `{"jsonrpc":"2.0","id":3,"result":{"resources":[]},"error":{"code":-32601,"message":"method not found"}}`, core.Malformed},
		{"uppercase_error_does_not_hide_error", http.StatusOK, `{"jsonrpc":"2.0","id":3,"result":{"resources":[]},"error":{"code":-32601,"message":"method not found"},"ERROR":null}`, core.Malformed},
		{"method_not_found", http.StatusOK, `{"jsonrpc":"2.0","id":3,"error":{"code":-32601,"message":"method not found"}}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resourceLists, toolCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Method string `json:"method"`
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
				case "tools/list":
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}}`)
				case "resources/list":
					resourceLists.Add(1)
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.response)
				case "tools/call":
					toolCalls.Add(1)
					http.Error(w, "unexpected tool call", http.StatusBadRequest)
				default:
					http.Error(w, "unexpected method", http.StatusBadRequest)
				}
			}))
			defer server.Close()

			result, err := QualifyStreamableHTTPMCP(context.Background(), server.URL)
			if resourceLists.Load() != 1 || toolCalls.Load() != 0 {
				t.Errorf("requests: resources/list=%d, tools/call=%d; want 1 and 0", resourceLists.Load(), toolCalls.Load())
			}
			if tc.status == http.StatusServiceUnavailable && (err == nil || !strings.Contains(err.Error(), "http status 503")) {
				t.Errorf("error = %v, want HTTP status 503", err)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && (len(result.ToolNames) != 1 || result.ToolNames[0] != "echo" || len(result.ResourceSummaries) != 0) {
				t.Errorf("tools = %v, resources = %v; want echo and no resources", result.ToolNames, result.ResourceSummaries)
			}
		})
	}
}
