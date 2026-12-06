package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPProbeDiscoversToolsAcrossPages(t *testing.T) {
	if mode := os.Getenv("POLIS_TEST_MCP_PAGINATION"); mode != "" {
		fixture := paginationFixture{mode: mode, logPath: os.Getenv("POLIS_TEST_MCP_PAGINATION_LOG")}
		decoder := json.NewDecoder(os.Stdin)
		for {
			var request rpcRequest
			if err := decoder.Decode(&request); err != nil {
				os.Exit(0)
			}
			if response := fixture.respond(request); response != nil {
				if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
					os.Exit(1)
				}
			}
		}
	}

	for _, transport := range []string{"http", "stdio"} {
		t.Run(transport, func(t *testing.T) {
			probe := func(mode string) (StdioProbeResult, string, error) {
				t.Helper()
				logPath := filepath.Join(t.TempDir(), "requests")
				var result StdioProbeResult
				var err error
				if transport == "http" {
					fixture := paginationFixture{mode: mode, logPath: logPath}
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var request rpcRequest
						if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
							http.Error(w, err.Error(), http.StatusBadRequest)
							return
						}
						response := fixture.respond(request)
						if response == nil {
							w.WriteHeader(http.StatusAccepted)
							return
						}
						w.Header().Set("Content-Type", "application/json")
						_ = json.NewEncoder(w).Encode(response)
					}))
					defer server.Close()
					result, err = QualifyStreamableHTTPMCP(context.Background(), server.URL)
				} else {
					command, executableErr := os.Executable()
					if executableErr != nil {
						t.Fatal(executableErr)
					}
					result, err = qualifyStdioMCP(context.Background(), command, []string{"-test.run=^TestMCPProbeDiscoversToolsAcrossPages$"}, []string{
						"POLIS_TEST_MCP_PAGINATION=" + mode,
						"POLIS_TEST_MCP_PAGINATION_LOG=" + logPath,
					})
				}
				requests, readErr := os.ReadFile(logPath)
				if readErr != nil {
					t.Fatalf("read fixture requests: %v (probe error: %v)", readErr, err)
				}
				return result, string(requests), err
			}

			t.Run("complete catalog", func(t *testing.T) {
				paged, requests, err := probe("paged")
				if err != nil {
					t.Fatal(err)
				}
				want := []string{"list_tickets", "read_ticket"}
				if !reflect.DeepEqual(paged.ToolNames, want) {
					t.Fatalf("tool names = %v, want %v", paged.ToolNames, want)
				}
				single, singleRequests, err := probe("single")
				if err != nil {
					t.Fatal(err)
				}
				if len(paged.ToolDescriptors) != len(want) || !reflect.DeepEqual(paged.ToolDescriptors, single.ToolDescriptors) {
					t.Fatalf("paged descriptors = %+v, single-page descriptors = %+v", paged.ToolDescriptors, single.ToolDescriptors)
				}
				if paged.DescriptorDigest == "" || paged.DescriptorDigest != single.DescriptorDigest {
					t.Fatalf("paged digest = %q, single-page digest = %q", paged.DescriptorDigest, single.DescriptorDigest)
				}
				if strings.Count(requests, "tools/list\n") != 2 || strings.Count(singleRequests, "tools/list\n") != 1 {
					t.Fatalf("unexpected requests: paged %q, single-page %q", requests, singleRequests)
				}
				if paged.ToolsCalled != 0 || single.ToolsCalled != 0 || strings.Contains(requests+singleRequests, "tools/call\n") {
					t.Fatalf("probe invoked a tool: paged requests %q, single-page requests %q", requests, singleRequests)
				}
			})

			t.Run("continuation error", func(t *testing.T) {
				_, requests, err := probe("error")
				if err == nil {
					t.Fatal("probe succeeded despite second-page RPC error")
				}
				if strings.Count(requests, "tools/list\n") != 2 || strings.Contains(requests, "tools/call\n") {
					t.Fatalf("unexpected requests: %q", requests)
				}
			})
		})
	}
}

type paginationFixture struct {
	mode    string
	logPath string
}

func (f paginationFixture) respond(request rpcRequest) map[string]any {
	response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
	rpcError := func(message string) map[string]any {
		response["error"] = map[string]any{"code": -32602, "message": message}
		return response
	}
	log, err := os.OpenFile(f.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return rpcError(err.Error())
	}
	_, err = fmt.Fprintln(log, request.Method)
	closeErr := log.Close()
	if err != nil || closeErr != nil {
		return rpcError("could not log request")
	}

	switch request.Method {
	case "initialize":
		response["result"] = json.RawMessage(`{"protocolVersion":"2024-11-05","serverInfo":{"name":"pagination","version":"1"}}`)
	case "notifications/initialized":
		return nil
	case "tools/list":
		const cursor = "more+2/="
		const first = `{"name":"list_tickets","inputSchema":{"type":"object"}}`
		const second = `{"name":"read_ticket","inputSchema":{"type":"object"}}`
		params, ok := request.Params.(map[string]any)
		switch {
		case ok && request.ID == 2 && len(params) == 0:
			if f.mode == "single" {
				response["result"] = json.RawMessage(`{"tools":[` + first + `,` + second + `]}`)
			} else {
				response["result"] = json.RawMessage(`{"tools":[` + first + `],"nextCursor":"` + cursor + `"}`)
			}
		case ok && request.ID == 3 && len(params) == 1 && params["cursor"] == cursor && f.mode != "single":
			if f.mode == "error" {
				return rpcError("continuation failed")
			}
			response["result"] = json.RawMessage(`{"tools":[` + second + `]}`)
		default:
			return rpcError("unexpected tools/list request")
		}
	case "resources/list":
		response["result"] = json.RawMessage(`{"resources":[]}`)
	default:
		return rpcError("unexpected method")
	}
	return response
}
