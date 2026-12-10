package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"time"

	"polis/internal/codex"
)

// openCodeLastTool 记录 work_current 之前最后一个非 work_current 工具调用，
// 与 Codex 路径 compaction_recovery.last_tool_before_this_read 字段保持一致。
type openCodeLastTool struct {
	Tool          string    `json:"tool"`
	CallID        string    `json:"call_id"`
	Status        string    `json:"status"`
	At            time.Time `json:"at"`
	ResultPreview string    `json:"result_preview,omitempty"`
}

const openCodeRecoveryPreviewRunes = 1500

var openCodeSnapshotUnavailable = json.RawMessage(`{"status":"snapshot unavailable; retry work_current"}`)

// withOpenCodeCompactionRecovery 包装员工工具处理器：OpenCode 自动压缩上下文后，
// 成功的 work_current 对象结果追加 compaction_recovery（Polis 记录快照与上一次工具结果）。
// 其他工具结果、带顶层 error 的 work_current 和非对象结果原样返回。
func withOpenCodeCompactionRecovery(ctx context.Context, state func(context.Context) (json.RawMessage, error), turnStarted time.Time, h ToolHandler) ToolHandler {
	if state == nil || h == nil {
		return h
	}
	var mu sync.Mutex
	var last *openCodeLastTool
	return func(name, callID string, args json.RawMessage) (json.RawMessage, bool) {
		raw, boundary := h(name, callID, args)
		mu.Lock()
		defer mu.Unlock()
		at := time.Now().UTC()
		failed, _ := codex.ToolReplyFailed(name, raw)
		if name != "work_current" {
			status := "returned"
			if failed {
				status = "returned an error"
			}
			preview := string(raw)
			if runes := []rune(preview); len(runes) > openCodeRecoveryPreviewRunes {
				preview = string(runes[:openCodeRecoveryPreviewRunes-1]) + "…"
			}
			last = &openCodeLastTool{Tool: name, CallID: callID, Status: status, At: at, ResultPreview: preview}
			return raw, boundary
		}
		if failed {
			return raw, boundary
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return raw, boundary
		}
		snapshot, err := state(ctx)
		trimmed := bytes.TrimSpace(snapshot)
		if err != nil || len(trimmed) == 0 || !json.Valid(trimmed) || string(trimmed) == "null" {
			snapshot = openCodeSnapshotUnavailable
		}
		recovery, err := json.Marshal(map[string]any{
			"turn_started_at":            turnStarted,
			"as_of":                      at,
			"last_tool_before_this_read": last,
			"polis_records":              snapshot,
		})
		if err != nil {
			return raw, boundary
		}
		fields["compaction_recovery"] = recovery
		updated, err := json.Marshal(fields)
		if err != nil {
			return raw, boundary
		}
		return updated, boundary
	}
}
