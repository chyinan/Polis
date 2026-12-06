package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"polis/internal/runner"
)

func TestCompactionNoteUsesMaintenanceThreadTools(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	recovery, err := NewCompactionRecovery(home, "task-test")
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(home, "protocol.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	incoming := make(chan Message, 1)
	write := toolReplayTestWriter(func(raw []byte) {
		var request Message
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Fatal(err)
		}
		var result json.RawMessage
		switch request.Method {
		case "hooks/list":
			result = json.RawMessage(`{"data":[]}`)
		case "thread/start":
			result = json.RawMessage(`{"thread":{"id":"plan-thread"},"model":"test-model","reasoningEffort":"medium","approvalPolicy":"never","sandbox":{"type":"readOnly"}}`)
		default:
			t.Fatalf("unexpected RPC %q", request.Method)
		}
		incoming <- Message{ID: request.ID, Result: result}
	})
	client := &Client{process: &runner.Process{In: write}, log: log, incoming: incoming, model: "test-model"}
	client.UseCompactionRecovery(recovery)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.StartThreadWithTools(ctx, "medium", MaintenanceTaskTools("plan", true), "Plan maintenance."); err != nil {
		t.Fatal(err)
	}

	assertNote := func(want string) {
		t.Helper()
		note, err := os.ReadFile(filepath.Join(home, "polis-continuation.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(note), want+".") {
			t.Errorf("continuation note = %q, want %q", note, want)
		}
	}

	recovery.beforeTool(client, "repository_read")
	assertNote("repository_read in progress")
	recovery.afterTool(ctx, client, TurnOptions{}, "repository_read", "read-go-mod", []byte(`{"data":"module polis"}`))
	assertNote("repository_read returned")
	recovery.beforeTool(client, "mcp_call")
	assertNote("unregistered_tool in progress")
}
