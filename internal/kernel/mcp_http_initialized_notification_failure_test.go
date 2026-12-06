package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"polis/internal/core"
)

func TestStreamableHTTPMCPStopsOnInitializedNotificationFailure(t *testing.T) {
	const notification = "notifications/initialized"
	for _, status := range []int{503, 202, 204} {
		for _, operation := range []string{"probe", "call"} {
			t.Run(fmt.Sprintf("%s/%d", operation, status), func(t *testing.T) {
				var mu sync.Mutex
				var methods []string
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Method string          `json:"method"`
						ID     json.RawMessage `json:"id"`
						Params struct {
							Name      string `json:"name"`
							Arguments struct {
								Text string `json:"text"`
							} `json:"arguments"`
						} `json:"params"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Errorf("decode request: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					mu.Lock()
					methods = append(methods, req.Method)
					mu.Unlock()

					w.Header().Set("Content-Type", "application/json")
					switch req.Method {
					case "initialize":
						_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{},"resources":{}},"serverInfo":{"name":"test","version":"1"}}}`)
					case notification:
						if req.ID != nil {
							t.Errorf("notification id = %s, want absent", req.ID)
						}
						w.WriteHeader(status)
					case "tools/list":
						_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}}`)
					case "resources/list":
						_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":3,"result":{"resources":[]}}`)
					case "tools/call":
						if req.Params.Name != "echo" || req.Params.Arguments.Text != "ok" {
							t.Errorf("unexpected tool call: %+v", req.Params)
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"ok"}]}}`)
					default:
						t.Errorf("unexpected method: %q", req.Method)
						w.WriteHeader(http.StatusBadRequest)
					}
				}))
				defer server.Close()

				wantMethods := []string{"initialize", notification}
				var err error
				if operation == "probe" {
					var result StdioProbeResult
					result, err = QualifyStreamableHTTPMCP(context.Background(), server.URL)
					if status == http.StatusServiceUnavailable {
						if len(result.ToolNames) != 0 {
							t.Errorf("probe tools = %v, want none", result.ToolNames)
						}
					} else {
						wantMethods = append(wantMethods, "tools/list", "resources/list")
						if !slices.Equal(result.ToolNames, []string{"echo"}) {
							t.Errorf("probe tools = %v, want [echo]", result.ToolNames)
						}
					}
				} else {
					var result StdioCallResult
					result, err = CallStreamableHTTPMCPTool(context.Background(), server.URL, "echo", json.RawMessage(`{"text":"ok"}`))
					if status == http.StatusServiceUnavailable {
						if result.ToolsCalled != 0 || len(result.Result) != 0 {
							t.Errorf("ToolsCalled = %d, result = %s; want 0 and empty", result.ToolsCalled, result.Result)
						}
					} else {
						wantMethods = append(wantMethods, "tools/call")
						var output struct {
							Content []struct {
								Type string `json:"type"`
								Text string `json:"text"`
							} `json:"content"`
						}
						if decodeErr := json.Unmarshal(result.Result, &output); decodeErr != nil ||
							result.ToolsCalled != 1 || result.IsError || len(output.Content) != 1 ||
							output.Content[0].Type != "text" || output.Content[0].Text != "ok" {
							t.Errorf("ToolsCalled = %d, IsError = %t, result = %s; want one successful call returning ok", result.ToolsCalled, result.IsError, result.Result)
						}
					}
				}

				if status == http.StatusServiceUnavailable {
					if !errors.Is(err, core.Denied) || !strings.Contains(err.Error(), "503") {
						t.Errorf("error = %v, want core.Denied with HTTP status 503", err)
					}
				} else if err != nil {
					t.Errorf("error = %v, want nil", err)
				}
				mu.Lock()
				defer mu.Unlock()
				if !slices.Equal(methods, wantMethods) {
					t.Errorf("methods = %v, want %v", methods, wantMethods)
				}
			})
		}
	}
}
