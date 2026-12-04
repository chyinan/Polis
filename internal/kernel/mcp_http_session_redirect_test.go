package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

func TestStreamableHTTPMCPUsesSessionIDAfterRedirect(t *testing.T) {
	const sessionHeader = "Mcp-Session-Id"
	var mu sync.Mutex
	var methods []string
	var sessionID string
	var entries, initializes, calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/entry":
			if len(r.Header.Values(sessionHeader)) != 0 {
				t.Error("entry received a session header")
				http.Error(w, "unexpected session at entry", http.StatusBadRequest)
				return
			}
			mu.Lock()
			entries++
			mu.Unlock()
			http.Redirect(w, r, "/mcp", http.StatusTemporaryRedirect)
			return
		case "/mcp":
		default:
			http.NotFound(w, r)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name      string `json:"name"`
				Arguments struct {
					Text string `json:"text"`
				} `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		methods = append(methods, req.Method)
		if req.Method == "initialize" {
			if len(r.Header.Values(sessionHeader)) != 0 {
				http.Error(w, "unexpected session on initialize", http.StatusBadRequest)
				return
			}
			initializes++
			sessionID = fmt.Sprintf("Session-%d_A", initializes)
			w.Header().Set(sessionHeader, sessionID)
		} else if sessionID == "" || r.Header.Get(sessionHeader) != sessionID {
			t.Errorf("%s session = %q, want %q", req.Method, r.Header.Get(sessionHeader), sessionID)
			http.Error(w, "missing or incorrect session", http.StatusBadRequest)
			return
		}

		var result string
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":"2024-11-05","capabilities":{"tools":{},"resources":{}},"serverInfo":{"name":"test","version":"1"}}`
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			result = `{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}`
		case "resources/list":
			result = `{"resources":[]}`
		case "tools/call":
			calls++
			if req.Params.Name != "echo" || req.Params.Arguments.Text != "ok" {
				http.Error(w, "unexpected tool or arguments", http.StatusBadRequest)
				return
			}
			result = `{"content":[{"type":"text","text":"ok"}],"isError":false}`
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	defer server.Close()

	ctx := context.Background()
	probe, err := QualifyStreamableHTTPMCP(ctx, server.URL+"/entry")
	if err != nil {
		t.Errorf("probe error = %v, want nil", err)
	}
	mu.Lock()
	probeMethods := []string{"initialize", "notifications/initialized", "tools/list", "resources/list"}
	if !slices.Equal(methods, probeMethods) || calls != 0 || !slices.Equal(probe.ToolNames, []string{"echo"}) {
		t.Errorf("probe methods = %v, calls = %d, tools = %v; want %v, zero calls and [echo]", methods, calls, probe.ToolNames, probeMethods)
	}
	mu.Unlock()

	call, err := CallStreamableHTTPMCPTool(ctx, server.URL+"/entry", "echo", json.RawMessage(`{"text":"ok"}`))
	if err != nil {
		t.Errorf("call error = %v, want nil", err)
	}
	var output struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(call.Result, &output); err != nil ||
		call.ToolsCalled != 1 || call.IsError || len(output.Content) != 1 ||
		output.Content[0].Type != "text" || output.Content[0].Text != "ok" {
		t.Errorf("ToolsCalled = %d, IsError = %t, result = %s; want one successful call returning ok (decode error: %v)", call.ToolsCalled, call.IsError, call.Result, err)
	}
	mu.Lock()
	defer mu.Unlock()
	wantMethods := append(probeMethods, "initialize", "notifications/initialized", "tools/call")
	if !slices.Equal(methods, wantMethods) || entries != len(wantMethods) || initializes != 2 || calls != 1 {
		t.Errorf("methods = %v, entry requests = %d, initializes = %d, calls = %d; want %v, %d entry requests, two initializations and one call", methods, entries, initializes, calls, wantMethods, len(wantMethods))
	}
}
