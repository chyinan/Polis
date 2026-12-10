package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 校验收据在后续无收据工具调用和上下文压缩之后仍应可恢复。
func TestCompactionRecoveryRetainsWorkspaceCheckReceiptAfterReceiptlessTool(t *testing.T) {
	const receiptID = "0123456789abcdef0123456789abcdef"
	const check = `{"receipt":{"tool":"workspace_check","id":"` + receiptID + `","status":"persisted"},"data":{"status":"PASS"}}`

	type packet struct {
		Recovery map[string]json.RawMessage `json:"compaction_recovery"`
	}
	setup := func(t *testing.T) (*CompactionRecovery, string, context.Context, *Client, TurnOptions) {
		home := t.TempDir()
		recovery, err := NewCompactionRecovery(home, "task-test")
		if err != nil {
			t.Fatal(err)
		}
		opts := TurnOptions{CompactionState: func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{}`), nil
		}}
		return recovery, home, context.Background(), &Client{}, opts
	}
	compact := func(t *testing.T, r *CompactionRecovery, ctx context.Context, c *Client, opts TurnOptions) map[string]json.RawMessage {
		r.pending = true
		r.synchronous = true
		result := r.afterTool(ctx, c, opts, "work_current", "read-1", []byte(`{"data":{}}`))
		var p packet
		if err := json.Unmarshal(result, &p); err != nil {
			t.Fatal(err)
		}
		if p.Recovery == nil {
			t.Fatalf("work_current did not return compaction_recovery: %s", result)
		}
		return p.Recovery
	}
	continuation := func(t *testing.T, home string) string {
		raw, err := os.ReadFile(filepath.Join(home, resumeFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	t.Run("receipt survives receiptless tool", func(t *testing.T) {
		r, home, ctx, c, opts := setup(t)
		r.afterTool(ctx, c, opts, "workspace_check", "check-1", []byte(check))
		r.afterTool(ctx, c, opts, "context_read", "read-0", []byte(`{"data":{}}`))
		recovery := compact(t, r, ctx, c, opts)

		var last struct {
			Tool string `json:"tool"`
		}
		if err := json.Unmarshal(recovery["last_tool_before_this_read"], &last); err != nil || last.Tool != "context_read" {
			t.Fatalf("last_tool_before_this_read changed meaning: %s", recovery["last_tool_before_this_read"])
		}
		raw, ok := recovery["last_workspace_check"]
		if !ok {
			t.Fatalf("compaction_recovery is missing last_workspace_check: %v", recovery)
		}
		var got struct {
			ReceiptID        string `json:"receipt_id"`
			CallID           string `json:"call_id"`
			At               string `json:"at"`
			ValidationStatus string `json:"validation_status"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.ReceiptID != receiptID || got.CallID != "check-1" || got.At == "" || got.ValidationStatus != "PASS" {
			t.Fatalf("unexpected last_workspace_check: %s", raw)
		}
		text := continuation(t, home)
		if !strings.Contains(text, receiptID) || !strings.Contains(text, "PASS") {
			t.Fatalf("continuation file lost the workspace_check receipt: %q", text)
		}
	})

	t.Run("failed check keeps earlier receipt", func(t *testing.T) {
		r, _, ctx, c, opts := setup(t)
		r.afterTool(ctx, c, opts, "workspace_check", "check-1", []byte(check))
		r.afterTool(ctx, c, opts, "workspace_check", "check-2", []byte(`{"error":"INTERNAL","receipt":{"id":"fedcba9876543210fedcba9876543210"}}`))
		recovery := compact(t, r, ctx, c, opts)
		var got struct {
			ReceiptID string `json:"receipt_id"`
		}
		if err := json.Unmarshal(recovery["last_workspace_check"], &got); err != nil || got.ReceiptID != receiptID {
			t.Fatalf("an erroring workspace_check replaced the earlier receipt: %s", recovery["last_workspace_check"])
		}
	})

	t.Run("workspace_replace invalidates receipt", func(t *testing.T) {
		r, home, ctx, c, opts := setup(t)
		r.afterTool(ctx, c, opts, "workspace_check", "check-1", []byte(check))
		r.afterTool(ctx, c, opts, "workspace_replace", "replace-1", []byte(`{"data":{"revision":2}}`))
		recovery := compact(t, r, ctx, c, opts)
		if raw, ok := recovery["last_workspace_check"]; ok {
			t.Fatalf("stale workspace_check receipt survived workspace_replace: %s", raw)
		}
		if text := continuation(t, home); strings.Contains(text, receiptID) {
			t.Fatalf("continuation file still cites the stale receipt: %q", text)
		}
	})
}
