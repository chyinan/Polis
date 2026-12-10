package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"polis/internal/codex"
	"polis/internal/runner"
)

// 在真实 Turn 生命周期内通过 MCP 桥调用工具，验证 OpenCode 压缩恢复数据。
func runOpenCodeCompactionTurn(t *testing.T, state func(context.Context) (json.RawMessage, error), handler ToolHandler, calls func(*openCodeTools)) {
	t.Helper()
	bridge := &openCodeTools{
		token:   "test-token",
		names:   map[string]bool{"work_current": true, "repository_read": true},
		replies: map[string]openCodeToolReply{},
	}
	session := &openCodeSession{
		process:  &runner.Process{In: &openCodeTurnInput{}},
		profile:  ExecutionProfile{TransportPolicy: codex.DefaultTransportPolicy()},
		bridge:   bridge,
		messages: make(chan acpMessage, 1),
		stop:     make(chan struct{}),
	}
	done := make(chan error, 1)
	go func() {
		_, err := session.Turn(context.Background(), "employee-thread", "Continue", codex.TurnOptions{CompactionState: state}, handler)
		done <- err
	}()
	stopped := false
	defer func() {
		if !stopped {
			close(session.stop)
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		bridge.mu.Lock()
		active := bridge.handler != nil
		bridge.mu.Unlock()
		if active {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("bridge handler was not installed by Turn")
		}
		time.Sleep(time.Millisecond)
	}
	calls(bridge)
	session.messages <- acpMessage{ID: json.RawMessage("1"), Result: json.RawMessage(`{"stopReason":"end_turn"}`)}
	select {
	case err := <-done:
		stopped = true
		if err != nil {
			t.Fatalf("turn error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not finish")
	}
}

func callOpenCodeCompactionTool(t *testing.T, bridge *openCodeTools, id int, name string) (string, bool) {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, id, name)
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+bridge.token)
	recorder := httptest.NewRecorder()
	bridge.ServeHTTP(recorder, request)
	var reply struct {
		Result struct {
			IsError *bool
			Content []struct{ Text string }
		}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
		t.Fatalf("decode %s reply: %v (%s)", name, err, recorder.Body)
	}
	if reply.Error != nil || len(reply.Result.Content) != 1 || reply.Result.IsError == nil {
		t.Fatalf("unexpected %s reply: %s", name, recorder.Body)
	}
	return reply.Result.Content[0].Text, *reply.Result.IsError
}

func compactJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		t.Fatalf("compact %s: %v", raw, err)
	}
	return out.String()
}

func TestOpenCodeWorkCurrentCarriesCompactionState(t *testing.T) {
	const readResult = `{"data":{"path":"README.md","content":"hello"}}`
	const workResult = `{"data":{"Task":{"ID":"task-1","Goal":"repair"}}}`
	const snapshot = `{"checkpoint":"next: run repository_verify"}`
	state := func(context.Context) (json.RawMessage, error) { return json.RawMessage(snapshot), nil }
	handler := func(name, _ string, _ json.RawMessage) (json.RawMessage, bool) {
		switch name {
		case "repository_read":
			return json.RawMessage(readResult), false
		case "work_current":
			return json.RawMessage(workResult), false
		}
		t.Errorf("unexpected tool %s", name)
		return json.RawMessage(`{}`), false
	}

	t.Run("recovery_added", func(t *testing.T) {
		runOpenCodeCompactionTurn(t, state, handler, func(bridge *openCodeTools) {
			readText, readFailed := callOpenCodeCompactionTool(t, bridge, 1, "repository_read")
			if readText != readResult || readFailed {
				t.Errorf("repository_read text = %s isError = %t; want unchanged handler output", readText, readFailed)
			}
			workText, workFailed := callOpenCodeCompactionTool(t, bridge, 2, "work_current")
			if workFailed {
				t.Errorf("work_current flagged as error: %s", workText)
			}
			if !strings.Contains(workText, "compaction_recovery") {
				t.Fatalf("work_current text lacks compaction_recovery: %s", workText)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(workText), &fields); err != nil {
				t.Fatalf("decode work_current: %v", err)
			}
			if got, want := compactJSON(t, fields["data"]), compactJSON(t, []byte(`{"Task":{"ID":"task-1","Goal":"repair"}}`)); got != want {
				t.Errorf("work_current data = %s, want %s", got, want)
			}
			var recovery struct {
				PolisRecords  json.RawMessage `json:"polis_records"`
				AsOf          time.Time       `json:"as_of"`
				TurnStartedAt time.Time       `json:"turn_started_at"`
				Last          *struct {
					Tool          string    `json:"tool"`
					CallID        string    `json:"call_id"`
					Status        string    `json:"status"`
					At            time.Time `json:"at"`
					ResultPreview string    `json:"result_preview"`
				} `json:"last_tool_before_this_read"`
			}
			if err := json.Unmarshal(fields["compaction_recovery"], &recovery); err != nil {
				t.Fatalf("decode compaction_recovery: %v", err)
			}
			if compactJSON(t, recovery.PolisRecords) != compactJSON(t, []byte(snapshot)) {
				t.Errorf("polis_records = %s, want %s", recovery.PolisRecords, snapshot)
			}
			if recovery.AsOf.IsZero() || recovery.TurnStartedAt.IsZero() || recovery.AsOf.Before(recovery.TurnStartedAt) {
				t.Errorf("as_of = %v, turn_started_at = %v", recovery.AsOf, recovery.TurnStartedAt)
			}
			if recovery.Last == nil || recovery.Last.Tool != "repository_read" || recovery.Last.CallID != "opencode-1" ||
				recovery.Last.Status != "returned" || recovery.Last.At.IsZero() || recovery.Last.ResultPreview != readResult {
				t.Errorf("last_tool_before_this_read = %+v, want repository_read opencode-1", recovery.Last)
			}
			replayed, _ := callOpenCodeCompactionTool(t, bridge, 2, "work_current")
			if replayed != workText {
				t.Errorf("replayed work_current = %s, want identical %s", replayed, workText)
			}
		})
	})

	t.Run("unavailable_snapshot", func(t *testing.T) {
		empty := func(context.Context) (json.RawMessage, error) { return json.RawMessage("null"), nil }
		runOpenCodeCompactionTurn(t, empty, handler, func(bridge *openCodeTools) {
			workText, _ := callOpenCodeCompactionTool(t, bridge, 1, "work_current")
			var fields struct {
				Recovery struct {
					PolisRecords json.RawMessage `json:"polis_records"`
				} `json:"compaction_recovery"`
			}
			if err := json.Unmarshal([]byte(workText), &fields); err != nil {
				t.Fatalf("decode work_current: %v", err)
			}
			if got := compactJSON(t, fields.Recovery.PolisRecords); got != `{"status":"snapshot unavailable; retry work_current"}` {
				t.Errorf("polis_records = %s, want unavailable status (%s)", got, workText)
			}
		})
	})

	t.Run("error_not_enhanced", func(t *testing.T) {
		const failure = `{"error":"INBOX_UNAVAILABLE","detail":"inbox offline"}`
		failing := func(name, _ string, _ json.RawMessage) (json.RawMessage, bool) {
			if name == "work_current" {
				return json.RawMessage(failure), false
			}
			return json.RawMessage(readResult), false
		}
		runOpenCodeCompactionTurn(t, state, failing, func(bridge *openCodeTools) {
			callOpenCodeCompactionTool(t, bridge, 1, "repository_read")
			text, failed := callOpenCodeCompactionTool(t, bridge, 2, "work_current")
			if text != failure || !failed {
				t.Errorf("failing work_current text = %s isError = %t; want unchanged error", text, failed)
			}
		})
	})

	t.Run("nil_state_unchanged", func(t *testing.T) {
		runOpenCodeCompactionTurn(t, nil, handler, func(bridge *openCodeTools) {
			callOpenCodeCompactionTool(t, bridge, 1, "repository_read")
			text, failed := callOpenCodeCompactionTool(t, bridge, 2, "work_current")
			if text != workResult || failed {
				t.Errorf("work_current without CompactionState = %s isError = %t; want unchanged", text, failed)
			}
		})
	})
}
