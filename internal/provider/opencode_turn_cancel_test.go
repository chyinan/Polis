package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"polis/internal/codex"
	"polis/internal/runner"
)

type openCodeTurnInput struct {
	bytes.Buffer
}

func (*openCodeTurnInput) Close() error { return nil }

func TestOpenCodeTurnCanceledBeforeDispatchDoesNotSendPrompt(t *testing.T) {
	newSession := func() (*openCodeSession, *openCodeTurnInput) {
		input := &openCodeTurnInput{}
		return &openCodeSession{
			process:  &runner.Process{In: input},
			profile:  ExecutionProfile{TransportPolicy: codex.DefaultTransportPolicy()},
			bridge:   &openCodeTools{},
			messages: make(chan acpMessage, 1),
			stop:     make(chan struct{}),
		}, input
	}

	const thread = "employee-thread"
	const prompt = "Read the assignment"
	canceledSession, canceledInput := newSession()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := canceledSession.Turn(ctx, thread, prompt, codex.TurnOptions{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("canceled turn error = %v, want context.Canceled", err)
	}
	if canceledInput.Len() != 0 || result.ProviderEgress != 0 || result.TurnCompleted {
		t.Errorf("canceled turn wrote %q, ProviderEgress = %d, TurnCompleted = %t; want no writes, zero egress, and an incomplete turn",
			canceledInput.String(), result.ProviderEgress, result.TurnCompleted)
	}
	if result.NativeSessionID != thread || result.StartedAt.IsZero() ||
		result.FinishedAt.IsZero() || result.FinishedAt.Before(result.StartedAt) {
		t.Errorf("canceled turn session = %q, started = %v, finished = %v",
			result.NativeSessionID, result.StartedAt, result.FinishedAt)
	}

	activeSession, activeInput := newSession()
	activeSession.messages <- acpMessage{
		ID:     json.RawMessage("1"),
		Result: json.RawMessage(`{"stopReason":"end_turn"}`),
	}
	result, err = activeSession.Turn(context.Background(), thread, prompt, codex.TurnOptions{}, nil)
	if err != nil || result.ProviderEgress != 1 || !result.TurnCompleted {
		t.Errorf("active turn error = %v, ProviderEgress = %d, TurnCompleted = %t; want success, one egress, and a completed turn",
			err, result.ProviderEgress, result.TurnCompleted)
	}
	decoder := json.NewDecoder(activeInput)
	var request acpMessage
	if err := decoder.Decode(&request); err != nil {
		t.Fatalf("decode active turn request: %v", err)
	}
	if request.Method != "session/prompt" || string(request.ID) != "1" {
		t.Errorf("active turn request method = %q, id = %s; want session/prompt with id 1", request.Method, request.ID)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Errorf("expected exactly one active turn request, got extra data %q or error %v", extra, err)
	}
}
