package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"polis/internal/core"
)

func TestStreamableHTTPToolCallReturnsTooLargeForOversizedSSELine(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct{ Name string }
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
			if req.Params.Name != "echo" {
				http.Error(w, "unexpected tool", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, `data: {"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"%s"}]}}`+"\n\n", req.ID, strings.Repeat("a", 300*1024))
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	result, err := CallStreamableHTTPMCPTool(context.Background(), server.URL, "echo", json.RawMessage(`{"text":"hello"}`))
	if got := calls.Load(); got != 1 {
		t.Errorf("tools/call requests = %d, want 1", got)
	}
	if result.ToolsCalled != 1 || len(result.Result) != 0 {
		t.Errorf("ToolsCalled = %d, result bytes = %d, want 1 and 0", result.ToolsCalled, len(result.Result))
	}
	if !errors.Is(err, core.TooLarge) {
		t.Errorf("error = %v, want error matching %v", err, core.TooLarge)
	}
	if _, err := readSSEResponse(iotest.ErrReader(io.ErrUnexpectedEOF), nil); err != io.ErrUnexpectedEOF {
		t.Errorf("SSE read error = %v, want %v", err, io.ErrUnexpectedEOF)
	}
}
