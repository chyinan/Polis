// pattern: Functional Core
package control

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"polis/internal/provider"
)

// classifyTurnFailure turns a provider Turn result into the outcome recorded
// in provider_terminal and a credential-free detail map. Every failure class
// carries failure_kind so worker_observations can separate runtime faults
// (timeout, ACP error, disconnect, abnormal stopReason) from other causes.
// Query: SELECT data->'usage'->>'failure_kind' ... FROM worker_observations
// WHERE reason='provider_terminal'.
func classifyTurnFailure(turn provider.TurnResult, err error, ctxErr error) (string, map[string]any) {
	detail := map[string]any{}
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		detail["failure_kind"] = "timeout"
		detail["deadline_exceeded"] = true
		detail["safe_message"] = "provider turn exceeded its deadline"
		return "transport_failure", detail
	}
	if ctxErr != nil {
		detail["failure_kind"] = "cancelled"
		detail["deadline_exceeded"] = false
		detail["safe_message"] = "worker context was cancelled before the turn finished"
		return "cancelled", detail
	}
	if err == nil {
		return turn.Outcome, detail
	}
	text := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		detail["failure_kind"] = "timeout"
		detail["safe_message"] = "provider turn exceeded its deadline"
	case strings.Contains(text, "ACP disconnected"):
		detail["failure_kind"] = "acp_disconnected"
		detail["safe_message"] = "OpenCode ACP connection closed during the turn"
	case strings.Contains(text, "failed (ACP"):
		detail["failure_kind"] = "acp_error"
		detail["safe_message"] = "OpenCode returned a JSON-RPC error"
		if code, ok := parseACPCode(text); ok {
			detail["acp_code"] = code
		}
	case turn.Outcome != "" && turn.Outcome != "end_turn":
		detail["failure_kind"] = "stop_reason"
		detail["stop_reason"] = turn.Outcome
		detail["safe_message"] = "OpenCode stopped with a non-end_turn stopReason"
	default:
		detail["failure_kind"] = "unknown"
		detail["safe_message"] = "provider turn failed for an unclassified reason"
	}
	return "transport_failure", detail
}

func parseACPCode(text string) (int, bool) {
	_, rest, ok := strings.Cut(text, "(ACP ")
	if !ok {
		return 0, false
	}
	var code int
	if _, err := fmt.Sscanf(rest, "%d", &code); err != nil {
		return 0, false
	}
	return code, true
}
