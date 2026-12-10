// Recovery state for the native Codex app-server. Only runtime-generated metadata
// goes through the developer-context hook; text from people and tools is returned
// as ordinary tool output with its source.
package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"polis/internal/core"
	"runtime"
	"strings"
	"time"
)

const resumeFile = "polis-continuation.txt"
const resumeInstruction = "Polis runtime: context compaction continued an existing assignment. Before replying or taking another action, call polis_work_current. Read the compaction_recovery data, then continue the unfinished work. Compaction itself is not new operator input."

type recoveryAction struct {
	ReceiptID     string    `json:"receipt_id,omitempty"`
	Tool          string    `json:"tool"`
	At            time.Time `json:"at"`
	Status        string    `json:"status"`
	CallID        string    `json:"call_id"`
	ResultPreview string    `json:"result_preview,omitempty"`
}

// workspaceCheckRecord keeps the latest workspace_check receipt across later
// receiptless tools. Only runtime metadata is stored: a ValidID receipt, the
// call ID, the time and a fixed validation enum.
type workspaceCheckRecord struct {
	ReceiptID        string    `json:"receipt_id"`
	CallID           string    `json:"call_id"`
	At               time.Time `json:"at"`
	ValidationStatus string    `json:"validation_status,omitempty"`
}

type CompactionRecovery struct {
	lastCheck                            *workspaceCheckRecord
	home, cwd, nativeHome, task, command string
	registered                           map[string]bool
	threadTools                          map[string]map[string]bool
	thread                               string
	modernEvents                         bool
	synchronous                          bool
	pending                              bool
	completed                            map[string]bool
	last                                 recoveryAction
	turnStarted                          time.Time
}

func NewCompactionRecovery(home, task string) (*CompactionRecovery, error) {
	if !core.ValidID(task) {
		return nil, fmt.Errorf("invalid recovery task id")
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	r := &CompactionRecovery{home: abs, task: task, cwd: "/work", nativeHome: "/home/codex", command: `cat ../home/codex/polis-continuation.txt`, completed: make(map[string]bool)}
	r.registered = recoveryToolNames(ProductEmployeeToolsWithDelegation())
	r.threadTools = make(map[string]map[string]bool)
	if runtime.GOOS == "windows" {
		r.nativeHome = abs
		r.cwd = filepath.Join(filepath.Dir(abs), "work")
		if err := os.MkdirAll(r.cwd, 0700); err != nil {
			return nil, err
		}
		r.command = `type ..\home\polis-continuation.txt`
	}
	if err := r.writeSnapshot("", time.Now().UTC(), "worker starting"); err != nil {
		return nil, err
	}
	hook := map[string]any{"hooks": map[string]any{"SessionStart": []any{map[string]any{"matcher": "^compact$", "hooks": []any{map[string]any{"type": "command", "command": r.command, "timeout": 5}}}}}}
	raw, err := json.Marshal(hook)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(abs, "hooks.json"), raw, 0600); err != nil {
		return nil, err
	}
	return r, nil
}

func (c *Client) UseCompactionRecovery(r *CompactionRecovery) { c.recovery = r }

func (r *CompactionRecovery) configureThread(ctx context.Context, c *Client, config map[string]any) {
	config["features.hooks"] = false
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := c.Request(probe, "hooks/list", map[string]any{"cwds": []string{r.cwd}})
	var listing struct {
		Data []struct {
			Hooks []struct {
				Key, SourcePath, CurrentHash, EventName, HandlerType, Command, Matcher, Source string
				Enabled, Async                                                                 bool
			}
			Errors []json.RawMessage
		}
	}
	if err != nil || json.Unmarshal(raw, &listing) != nil || len(listing.Data) != 1 || len(listing.Data[0].Errors) != 0 || len(listing.Data[0].Hooks) != 1 {
		return
	}
	h := listing.Data[0].Hooks[0]
	if !h.Enabled || h.Async || h.Source != "user" || h.EventName != "sessionStart" || h.Matcher != "^compact$" || h.HandlerType != "command" || h.Command != r.command || filepath.Clean(h.SourcePath) != filepath.Join(r.nativeHome, "hooks.json") || h.Key == "" || h.CurrentHash == "" {
		return
	}
	config["features.hooks"] = true
	config["hooks.state"] = map[string]any{h.Key: map[string]string{"trusted_hash": h.CurrentHash}}
	r.synchronous = true
}

// Write before replying to each tool call. Atomic replacement keeps a hook
// racing a tool completion from seeing a partially written snapshot.
func (r *CompactionRecovery) writeSnapshot(tool string, at time.Time, status string) error {
	text := fmt.Sprintf("%s\nPolis task ID: %s. Runtime observation at %s: %s %s. Consult work_current for attributed instructions, checkpoint and result.", resumeInstruction, r.task, at.Format(time.RFC3339Nano), tool, status)
	if r.last.ReceiptID != "" {
		text += " Last recorded receipt: " + r.last.ReceiptID + "."
	}
	if check := r.lastCheck; check != nil && core.ValidID(check.ReceiptID) {
		verdict := "UNKNOWN"
		if check.ValidationStatus != "" {
			verdict = check.ValidationStatus
		}
		text += " Last workspace_check receipt: " + check.ReceiptID + " (validation " + verdict + ")."
	}
	tmp, err := os.CreateTemp(r.home, ".resume-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(text)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(r.home, resumeFile))
}

func recoveryToolNames(tools []any) map[string]bool {
	names := make(map[string]bool)
	for _, definition := range tools {
		fields, _ := definition.(map[string]any)
		fullName, _ := fields["name"].(string)
		name, ok := strings.CutPrefix(fullName, "polis_")
		if ok && name != "" && strings.IndexFunc(name, func(ch rune) bool {
			return !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '_')
		}) == -1 {
			names[name] = true
		}
	}
	return names
}

func (r *CompactionRecovery) safeToolName(name string) string {
	names := r.threadTools[r.thread]
	if r.thread == "" {
		names = r.registered
	}
	if names[name] {
		return name
	}
	return "unregistered_tool"
}

func (r *CompactionRecovery) beforeTool(c *Client, tool string) {
	// The tool name is supplied by the model: only registered names enter the
	// higher-priority hook. Free-form arguments and results stay at tool level.
	allowed := r.safeToolName(tool)
	if err := r.writeSnapshot(allowed, time.Now().UTC(), "in progress"); err != nil {
		_ = c.record("compaction_snapshot_error", map[string]string{"phase": "tool_start"})
	}
}

func (r *CompactionRecovery) afterTool(ctx context.Context, c *Client, opts TurnOptions, tool, id string, result []byte) []byte {
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil || fields == nil {
		return result
	}
	at := time.Now().UTC()
	state := "returned"
	if code := fields["error"]; len(code) > 0 && string(code) != `""` {
		state = "returned an error"
	}
	var receipt struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fields["receipt"], &receipt)
	preview := string(result)
	original := preview
	if tool == "task_submit" && string(fields["error"]) == `"PEER_CHANGE_PENDING"` {
		// Put the submission diagnosis and message metadata before the long body.
		var message struct {
			ID                  string `json:"id"`
			Sender              string `json:"sender"`
			ChangesRequirements bool   `json:"changes_requirements"`
			Body                string `json:"body"`
		}
		if json.Unmarshal(fields["peer_message"], &message) == nil && message.ChangesRequirements {
			deferred := struct {
				Error       json.RawMessage `json:"error"`
				Detail      json.RawMessage `json:"detail"`
				PeerMessage any             `json:"peer_message"`
			}{fields["error"], fields["detail"], message}
			if raw, err := json.Marshal(deferred); err == nil {
				preview = string(raw)
			}
		}
	}
	if data := fields["data"]; len(data) > 0 && len(fields["operator_instructions"]) > 0 &&
		(tool == "workspace_check" || (tool == "peer_receive" && state == "returned")) {
		// Keep the tool data visible when an attached instruction fills the preview.
		preview = string(data)
	}
	if data, peer := fields["data"], fields["peer_message"]; tool == "workspace_check" &&
		len(data) > 0 && len(peer) > 0 && (len(fields["operator_instructions"]) > 0 || len([]rune(preview)) > 1500) {
		// Keep the validation report and peer message metadata ahead of the body.
		var message struct {
			ID                  string `json:"id"`
			Sender              string `json:"sender"`
			ChangesRequirements *bool  `json:"changes_requirements,omitempty"`
			Body                string `json:"body"`
		}
		if json.Unmarshal(peer, &message) == nil {
			ordered := struct {
				Data        json.RawMessage `json:"data"`
				PeerMessage any             `json:"peer_message"`
			}{data, &message}
			reorder := message.ChangesRequirements != nil && *message.ChangesRequirements
			if !reorder && message.ID != "" && message.Sender != "" && message.Body != "" && len([]rune(preview)) > 1500 {
				// Check the encoded prefix so JSON escapes count toward the preview limit.
				body := message.Body
				for _, first := range body {
					message.Body = string(first)
					break
				}
				prefix, err := json.Marshal(ordered)
				reorder = err == nil && len([]rune(string(prefix)))-len(`"}}`) <= 1500
				message.Body = body
			}
			if reorder {
				if raw, err := json.Marshal(ordered); err == nil {
					preview = string(raw)
				}
			}
		}
	}
	if tool == "peer_receive" && state == "returned" && len([]rune(preview)) > 1500 {
		// Keep message metadata ahead of the body when the preview is truncated.
		var message struct {
			ID                  string `json:"id"`
			Sender              string `json:"sender"`
			ChangesRequirements *bool  `json:"changes_requirements"`
			Body                string `json:"body"`
		}
		if json.Unmarshal(fields["data"], &message) == nil && message.ChangesRequirements != nil {
			if raw, err := json.Marshal(message); err == nil {
				preview = string(raw)
			}
		}
	}
	if data := fields["data"]; len(data) > 0 && tool == "mcp_call" {
		type mcpReceipt struct {
			ID      string          `json:"id"`
			Outcome string          `json:"outcome"`
			Result  json.RawMessage `json:"resultJson"`
			Code    string          `json:"code"`
			Error   json.RawMessage `json:"errorJson,omitempty"`
		}
		var m mcpReceipt
		if json.Unmarshal(data, &m) == nil {
			receipt.ID = m.ID
			switch m.Outcome {
			case "denied", "failed", "timeout":
				state = "returned an error"
			}
			peer := fields["peer_message"]
			raw, _ := json.Marshal(struct {
				PeerMessage json.RawMessage `json:"peer_message,omitempty"`
				mcpReceipt
			}{peer, m})
			preview = string(raw)
			if len(peer) > 0 && len([]rune(preview)) > 1500 {
				// Fit the receipt and message metadata before the body when possible.
				var message struct {
					ID                  string `json:"id"`
					Sender              string `json:"sender"`
					ChangesRequirements *bool  `json:"changes_requirements,omitempty"`
					Body                string `json:"body,omitempty"`
				}
				if json.Unmarshal(peer, &message) == nil && message.Body != "" {
					body := message.Body
					message.Body = ""
					ordered := struct {
						mcpReceipt
						PeerMessage any `json:"peer_message"`
					}{m, &message}
					metadata, _ := json.Marshal(ordered)
					if len([]rune(string(metadata)))+len(`,"body":"`) <= 1500 {
						message.Body = body
						raw, _ := json.Marshal(ordered)
						preview = string(raw)
					} else if bodyRunes := []rune(body); len(bodyRunes) > 1500 && len([]rune(string(m.Result))) > 1500 {
						// Leave room for the result after the peer metadata and a body excerpt.
						if message.ChangesRequirements == nil {
							changesRequirements := false
							message.ChangesRequirements = &changesRequirements
						}
						message.Body = string(bodyRunes[:100]) + "…"
						raw, _ := json.Marshal(struct {
							ID          string          `json:"id"`
							Outcome     string          `json:"outcome"`
							Code        string          `json:"code"`
							PeerMessage any             `json:"peer_message"`
							Result      json.RawMessage `json:"resultJson"`
						}{m.ID, m.Outcome, m.Code, &message, m.Result})
						preview = string(raw)
					}
				}
			}
		}
	}
	switch {
	case tool == "workspace_check" && state == "returned" && core.ValidID(receipt.ID):
		var report struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(fields["data"], &report)
		verdict := ""
		switch report.Status {
		case "PASS", "FAIL":
			verdict = report.Status
		}
		r.lastCheck = &workspaceCheckRecord{ReceiptID: receipt.ID, CallID: id, At: at, ValidationStatus: verdict}
	case tool == "workspace_replace" && state == "returned":
		// A changed workspace is no longer proven by the earlier receipt.
		r.lastCheck = nil
	}
	if r.pending && state == "returned" && (tool == "work_current" || !r.synchronous) {
		var snapshot json.RawMessage
		snapshotAvailable := false
		if opts.CompactionState != nil {
			var err error
			snapshot, err = opts.CompactionState(ctx)
			if err != nil || len(snapshot) == 0 || !json.Valid(snapshot) || string(bytes.TrimSpace(snapshot)) == "null" {
				snapshot = json.RawMessage(`{"status":"snapshot unavailable; retry work_current"}`)
			} else {
				snapshotAvailable = true
			}
		}
		packet := map[string]any{"turn_started_at": r.turnStarted, "as_of": at, "last_tool_before_this_read": r.last, "polis_records": snapshot}
		if r.lastCheck != nil {
			packet["last_workspace_check"] = r.lastCheck
		}
		recovery, err := json.Marshal(packet)
		if err == nil {
			fields["compaction_recovery"] = recovery
			if updated, err := json.Marshal(fields); err == nil {
				result = updated
				if snapshotAvailable {
					r.pending = false
				}
			}
		}
	}
	if preview == original && len(fields["operator_instructions"]) > 0 && len([]rune(preview)) > 1500 {
		// Attached instructions are repeated in polis_records; keep the tool outcome first.
		ordered := struct {
			Error                json.RawMessage `json:"error,omitempty"`
			Detail               json.RawMessage `json:"detail,omitempty"`
			Receipt              json.RawMessage `json:"receipt,omitempty"`
			Data                 json.RawMessage `json:"data,omitempty"`
			InboxError           json.RawMessage `json:"inbox_error,omitempty"`
			PeerMessage          json.RawMessage `json:"peer_message,omitempty"`
			OperatorInstructions json.RawMessage `json:"operator_instructions,omitempty"`
		}{fields["error"], fields["detail"], fields["receipt"], fields["data"], fields["inbox_error"], fields["peer_message"], fields["operator_instructions"]}
		if raw, err := json.Marshal(ordered); err == nil {
			preview = string(raw)
		}
	}
	if runes := []rune(preview); len(runes) > 1500 {
		preview = string(runes[:1500]) + "…"
	}
	// Retrieval of a recovery packet must not erase the last substantive action.
	if tool != "work_current" || r.last.Tool == "" {
		if !core.ValidID(receipt.ID) {
			receipt.ID = ""
		}
		r.last = recoveryAction{ReceiptID: receipt.ID, Tool: tool, At: at, Status: state, CallID: id, ResultPreview: preview}
	}
	allowed := r.safeToolName(tool)
	if err := r.writeSnapshot(allowed, at, state); err != nil {
		_ = c.record("compaction_snapshot_error", map[string]string{"phase": "tool_result"})
	}
	return result
}

func (r *CompactionRecovery) onItem(ctx context.Context, c *Client, m Message, thread, turn string) error {
	if m.Method == "thread/compacted" {
		// Modern servers emit an item as well; that item has a stable ID.
		if r.modernEvents || r.pending {
			return nil
		}
		r.pending = true
		if err := c.record("polis_compaction", map[string]any{"method": m.Method, "thread": thread, "turn": turn, "synchronous_hook": r.synchronous}); err != nil {
			return err
		}
		if !r.synchronous {
			return r.appendRecoveryReminder(ctx, c, thread)
		}
		return nil
	}
	if m.Method == "hook/completed" && r.synchronous && r.pending {
		var event struct {
			Run struct{ EventName, Status, SourcePath string }
		}
		if json.Unmarshal(m.Params, &event) == nil && event.Run.EventName == "sessionStart" && event.Run.Status != "completed" && filepath.Clean(event.Run.SourcePath) == filepath.Join(r.nativeHome, "hooks.json") {
			r.synchronous = false
			return r.appendRecoveryReminder(ctx, c, thread)
		}
	}
	if m.Method != "item/started" && m.Method != "item/completed" {
		return nil
	}
	var p struct{ Item struct{ Type, ID string } }
	if json.Unmarshal(m.Params, &p) != nil || p.Item.Type != "contextCompaction" || p.Item.ID == "" {
		return nil
	}
	r.modernEvents = true
	if r.completed[p.Item.ID] {
		return nil
	}
	if m.Method == "item/completed" {
		r.completed[p.Item.ID] = true
		r.pending = true
	}
	if err := c.record("polis_compaction", map[string]any{"method": m.Method, "thread": thread, "turn": turn, "item": p.Item.ID, "synchronous_hook": r.synchronous}); err != nil {
		return err
	}
	if m.Method == "item/completed" && !r.synchronous {
		return r.appendRecoveryReminder(ctx, c, thread)
	}
	return nil
}

func (r *CompactionRecovery) appendRecoveryReminder(ctx context.Context, c *Client, thread string) error {
	fallback, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	last, _ := json.Marshal(map[string]any{
		"tool":   r.safeToolName(r.last.Tool),
		"at":     r.last.At,
		"status": r.last.Status,
	})
	text := resumeInstruction + "\nPrevious Polis tool activity (historical data): " + string(last)
	item := map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]string{"type": "output_text", "text": text}}}
	_, err := c.Request(fallback, "thread/inject_items", map[string]any{"threadId": thread, "items": []any{item}})
	if err != nil {
		return c.record("compaction_append_unavailable", map[string]string{"thread": thread})
	}
	return nil
}
