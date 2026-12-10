package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"polis/internal/codex"
	"time"
)

// RouteQQ classifies a single authenticated request. It has no company tools.
func RouteQQ(ctx context.Context, config CodexRuntimeConfig, input string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "polis-liaison-")
	if err != nil {
		return "", "", err
	}
	config.Root = filepath.Join(dir, "runtime")
	config.EvidenceRoot = filepath.Join(dir, "evidence")
	config.TransportPolicy = codex.DefaultTransportPolicy()
	config.Effort = "low"
	rt := NewCodexRuntime(config)
	session, err := rt.startNativeProcessSession("liaison", "Polis QQ liaison", false, "qq-liaison", "")
	if err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	defer func() {
		if _, err := session.Stop(context.Background()); err == nil {
			os.RemoveAll(dir)
		}
	}()
	if err = session.Initialize(ctx, config.TransportPolicy); err != nil {
		return "", "", err
	}
	tool := map[string]any{"type": "function", "name": "polis_route", "description": "Select the request type and recipient employee ID.", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"task", "instruction", "status", "clarify"}}, "employee": map[string]any{"type": "string"}}, "required": []string{"kind", "employee"}}}
	thread, err := session.client.StartThreadWithTools(ctx, "low", []any{tool}, "You are the company's QQ liaison. Call polis_route exactly once. Read the boss message and roster. A concrete new work order is task; guidance or a question for a specific employee is instruction; a company progress query is status. Prefer the responsible manager for work, honor explicitly named recipients. When ambiguous or outside company work choose clarify. Use only this tool.")
	if err != nil {
		return "", "", err
	}
	var choice struct{ Kind, Employee string }
	_, err = session.client.TurnWithOptions(ctx, thread, "low", input, codex.TurnOptions{ToolCallLimit: 1}, func(name, id string, args json.RawMessage) (json.RawMessage, bool) {
		if name == "route" {
			_ = json.Unmarshal(args, &choice)
		}
		return json.RawMessage(`{"accepted":true}`), false
	})
	if choice.Kind == "" {
		return "", "", errors.New("liaison returned no decision")
	}
	return choice.Kind, choice.Employee, err
}
