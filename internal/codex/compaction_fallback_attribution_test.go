package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"polis/internal/runner"
)

func TestLegacyCompactionKeepsResultPreviewInToolResponse(t *testing.T) {
	const thread = "test-thread"
	const turn = "test-turn"
	const marker = "workspace-note-77178369"

	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	recovery, err := NewCompactionRecovery(home, "task-test")
	if err != nil {
		t.Fatal(err)
	}
	recovery.thread = thread
	recovery.threadTools[thread] = recoveryToolNames(ProductEmployeeTools())

	log, err := os.Create(filepath.Join(home, "protocol.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	incoming := make(chan Message, 1)
	var injections []json.RawMessage
	write := toolReplayTestWriter(func(raw []byte) {
		var request Message
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Fatal(err)
		}
		if request.Method != "thread/inject_items" {
			t.Fatalf("unexpected RPC %q", request.Method)
		}
		injections = append(injections, request.Params)
		incoming <- Message{ID: request.ID, Result: json.RawMessage(`{}`)}
	})
	client := &Client{process: &runner.Process{In: write}, log: log, incoming: incoming}
	client.UseCompactionRecovery(recovery)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	recovery.afterTool(ctx, client, TurnOptions{}, "workspace_read", "read-1",
		[]byte(`{"data":{"Content":"workspace-note-77178369"}}`))
	event := Message{
		Method: "thread/compacted",
		Params: json.RawMessage(`{"threadId":"test-thread","turnId":"test-turn"}`),
	}
	if err := recovery.onItem(ctx, client, event, thread, turn); err != nil {
		t.Fatal(err)
	}

	if len(injections) != 1 {
		t.Fatalf("got %d injection requests, want 1", len(injections))
	}
	var injected struct {
		ThreadID string `json:"threadId"`
		Items    []struct {
			Type    string
			Role    string
			Content []struct{ Type, Text string }
		}
	}
	if err := json.Unmarshal(injections[0], &injected); err != nil {
		t.Fatal(err)
	}
	if injected.ThreadID != thread || len(injected.Items) != 1 {
		t.Fatalf("expected one reminder for %s, got %s", thread, injections[0])
	}
	item := injected.Items[0]
	if item.Type != "message" || item.Role != "assistant" || len(item.Content) != 1 ||
		item.Content[0].Type != "output_text" || !strings.Contains(item.Content[0].Text, "polis_work_current") {
		t.Fatalf("expected an assistant reminder to call polis_work_current, got %s", injections[0])
	}
	if count := bytes.Count(injections[0], []byte(marker)); count != 0 {
		t.Errorf("assistant injection contains workspace result marker %d time(s), want 0", count)
	}

	records := json.RawMessage(`{"checkpoint":"saved"}`)
	opts := TurnOptions{CompactionState: func(context.Context) (json.RawMessage, error) {
		return records, nil
	}}
	reply := recovery.afterTool(ctx, client, opts, "work_current", "current-1", []byte(`{"data":{}}`))
	var response struct {
		Recovery struct {
			LastTool struct {
				Tool          string
				CallID        string `json:"call_id"`
				ResultPreview string `json:"result_preview"`
			} `json:"last_tool_before_this_read"`
			Records json.RawMessage `json:"polis_records"`
		} `json:"compaction_recovery"`
	}
	if err := json.Unmarshal(reply, &response); err != nil {
		t.Fatal(err)
	}
	last := response.Recovery.LastTool
	if last.Tool != "workspace_read" || last.CallID != "read-1" || !strings.Contains(last.ResultPreview, marker) {
		t.Errorf("work_current lost workspace_read identity or preview: %+v", last)
	}
	if !bytes.Equal(response.Recovery.Records, records) {
		t.Errorf("polis_records = %s, want %s", response.Recovery.Records, records)
	}
}
