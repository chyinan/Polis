package control

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"polis/internal/provider"
)

func TestClassifyTurnFailure(t *testing.T) {
	cases := []struct {
		name        string
		turn        provider.TurnResult
		err         error
		ctxErr      error
		wantOutcome string
		wantKind    string
	}{
		{"context cancelled", provider.TurnResult{}, errors.New("x"), context.Canceled, "cancelled", "cancelled"},
		{"deadline from context", provider.TurnResult{}, errors.New("x"), context.DeadlineExceeded, "transport_failure", "timeout"},
		{"turn timeout", provider.TurnResult{}, context.DeadlineExceeded, nil, "transport_failure", "timeout"},
		{"wrapped timeout", provider.TurnResult{}, fmt.Errorf("turn: %w", context.DeadlineExceeded), nil, "transport_failure", "timeout"},
		{"acp disconnected", provider.TurnResult{}, errors.New("OpenCode ACP disconnected"), nil, "transport_failure", "acp_disconnected"},
		{"acp error", provider.TurnResult{}, errors.New("OpenCode session/prompt failed (ACP -32603): boom"), nil, "transport_failure", "acp_error"},
		{"abnormal stop reason", provider.TurnResult{Outcome: "max_tokens"}, errors.New("stopped"), nil, "transport_failure", "stop_reason"},
		{"unknown", provider.TurnResult{}, errors.New("something else"), nil, "transport_failure", "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outcome, detail := classifyTurnFailure(tc.turn, tc.err, tc.ctxErr)
			if outcome != tc.wantOutcome {
				t.Fatalf("outcome = %q, want %q", outcome, tc.wantOutcome)
			}
			if detail["failure_kind"] != tc.wantKind {
				t.Fatalf("failure_kind = %v, want %q", detail["failure_kind"], tc.wantKind)
			}
			if _, ok := detail["safe_message"]; !ok {
				t.Fatal("safe_message missing")
			}
		})
	}
}

func TestClassifyTurnFailureTimeout(t *testing.T) {
	outcome, detail := classifyTurnFailure(provider.TurnResult{}, errors.New("context deadline exceeded"), context.DeadlineExceeded)
	if outcome != "transport_failure" {
		t.Fatalf("outcome = %q, want transport_failure", outcome)
	}
	if detail["failure_kind"] != "timeout" {
		t.Fatalf("failure_kind = %v, want timeout", detail["failure_kind"])
	}
	wrapped := fmt.Errorf("turn: %w", context.DeadlineExceeded)
	if outcome, detail = classifyTurnFailure(provider.TurnResult{}, errors.New("x"), wrapped); outcome != "transport_failure" || detail["failure_kind"] != "timeout" {
		t.Fatalf("wrapped deadline got %q %v", outcome, detail)
	}
}

func TestClassifyTurnFailureCancelled(t *testing.T) {
	outcome, detail := classifyTurnFailure(provider.TurnResult{}, errors.New("x"), context.Canceled)
	if outcome != "cancelled" {
		t.Fatalf("outcome = %q, want cancelled", outcome)
	}
	if detail["failure_kind"] != "cancelled" {
		t.Fatalf("failure_kind = %v, want cancelled", detail["failure_kind"])
	}
}

func TestClassifyTurnFailureStopReason(t *testing.T) {
	outcome, detail := classifyTurnFailure(provider.TurnResult{Outcome: "max_tokens"}, errors.New("OpenCode stopped: max_tokens"), nil)
	if outcome != "transport_failure" {
		t.Fatalf("outcome = %q, want transport_failure", outcome)
	}
	if detail["failure_kind"] != "stop_reason" {
		t.Fatalf("failure_kind = %v, want stop_reason", detail["failure_kind"])
	}
	if detail["stop_reason"] != "max_tokens" {
		t.Fatalf("stop_reason = %v, want max_tokens", detail["stop_reason"])
	}
}

func TestClassifyTurnFailureACPCode(t *testing.T) {
	_, detail := classifyTurnFailure(provider.TurnResult{}, errors.New("OpenCode session/prompt failed (ACP -32603): boom"), nil)
	if detail["acp_code"] != -32603 {
		t.Fatalf("acp_code = %v, want -32603", detail["acp_code"])
	}
}

func TestClassifyTurnFailureNoError(t *testing.T) {
	outcome, detail := classifyTurnFailure(provider.TurnResult{Outcome: "end_turn"}, nil, nil)
	if outcome != "end_turn" || len(detail) != 0 {
		t.Fatalf("got %q %v", outcome, detail)
	}
}
