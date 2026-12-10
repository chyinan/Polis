package kernel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// stderr-flood 夹具：子进程先向 stderr 写入约 1 MiB 日志，再按 stdio MCP 协议应答。
// 放在 init 中执行，避免修改受保护的既有 TestMain。
func init() {
	if os.Getenv("POLIS_MCP_FIXTURE") != "stderr-flood" {
		return
	}
	line := []byte("polis stderr flood fixture: verbose server log line\n")
	flood := bytes.Repeat(line, (1<<20)/len(line)+1)
	if _, err := os.Stderr.Write(flood); err != nil {
		os.Exit(1)
	}
	if err := runStderrFloodFixture(os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func runStderrFloodFixture(in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	for {
		body, err := readMCPFrame(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(body, &request) != nil {
			return errors.New("malformed fixture request")
		}
		if len(request.ID) == 0 {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "serverInfo": map[string]string{"name": "polis-fixture", "version": "0"}, "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "polis_probe_ping", "inputSchema": map[string]any{"type": "object"}}}}
		case "resources/list":
			result = map[string]any{"resources": []any{map[string]any{"uri": "polis://probe/ping", "name": "Probe ping"}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "pong"}}, "isError": false}
		default:
			return errors.New("unexpected method " + request.Method)
		}
		if err = writeMCP(out, map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
			return err
		}
	}
}

func TestCallStdioMCPToolDrainsVerboseStderr(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := callStdioMCPTool(ctx, executable, []string{"-test.run=^$"}, "polis_probe_ping", json.RawMessage(`{}`), []string{"POLIS_MCP_FIXTURE=stderr-flood"})
	if err != nil {
		t.Fatalf("call err = %v (stderr summary %d bytes)", err, len(result.StderrSummary))
	}
	if result.ToolsCalled != 1 || result.IsError || !strings.Contains(string(result.Result), "pong") {
		t.Fatalf("call result = %+v", result)
	}
	if len(result.StderrSummary) == 0 || len(result.StderrSummary) > maxToolCallStderr {
		t.Fatalf("stderr summary length = %d, want 1..%d", len(result.StderrSummary), maxToolCallStderr)
	}
}

func TestQualifyStdioMCPDrainsVerboseStderr(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := qualifyStdioMCP(ctx, executable, []string{"-test.run=^$"}, []string{"POLIS_MCP_FIXTURE=stderr-flood"})
	if err != nil {
		t.Fatalf("probe err = %v", err)
	}
	if result.ToolsCalled != 0 || len(result.ToolNames) != 1 || result.ToolNames[0] != "polis_probe_ping" {
		t.Fatalf("probe = %+v", result)
	}
}
