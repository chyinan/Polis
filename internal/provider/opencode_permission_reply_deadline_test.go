package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"polis/internal/codex"
	"polis/internal/runner"
)

const permissionRequestID = `"permission-42"`

type observedOpenCodePermissionWriter struct {
	*io.PipeWriter
	entered chan struct{}
	exited  chan struct{}
}

func (w *observedOpenCodePermissionWriter) Write(p []byte) (int, error) {
	var reply struct {
		ID     json.RawMessage
		Result struct {
			Outcome struct{ Outcome string }
		}
	}
	if json.Unmarshal(p, &reply) == nil && string(reply.ID) == permissionRequestID &&
		reply.Result.Outcome.Outcome == "cancelled" {
		close(w.entered)
		defer close(w.exited)
	}
	return w.PipeWriter.Write(p)
}

func TestOpenCodeTurnDeadlineInterruptsBlockedPermissionReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		input := &observedOpenCodePermissionWriter{
			PipeWriter: writer,
			entered:    make(chan struct{}),
			exited:     make(chan struct{}),
		}
		policy := codex.DefaultTransportPolicy()
		policy.TotalTurnDeadline = time.Second
		session := &openCodeSession{
			process:  &runner.Process{In: input},
			profile:  ExecutionProfile{TransportPolicy: policy},
			bridge:   &openCodeTools{},
			messages: make(chan acpMessage, 1),
			stop:     make(chan struct{}),
		}
		type outcome struct {
			result TurnResult
			err    error
		}
		done := make(chan outcome, 1)
		go func() {
			result, err := session.Turn(context.Background(), "employee-thread", "Read the assignment", codex.TurnOptions{}, nil)
			done <- outcome{result, err}
		}()

		prompt, err := bufio.NewReader(reader).ReadBytes('\n')
		var request acpMessage
		if err != nil || json.Unmarshal(prompt, &request) != nil || request.Method != "session/prompt" {
			_ = reader.Close()
			<-done
			t.Fatalf("expected a complete session/prompt, got %q with read error %v", prompt, err)
		}
		session.messages <- acpMessage{
			JSONRPC: "2.0",
			ID:      json.RawMessage(permissionRequestID),
			Method:  "session/request_permission",
		}

		guard := time.NewTimer(2 * policy.TotalTurnDeadline)
		defer guard.Stop()
		select {
		case <-input.entered:
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("Turn did not start writing the cancelled reply for the permission request")
		}

		select {
		case got := <-done:
			if !errors.Is(got.err, context.DeadlineExceeded) || got.result.TurnCompleted {
				t.Errorf("Turn returned error %v and TurnCompleted = %t, want DeadlineExceeded and an incomplete turn", got.err, got.result.TurnCompleted)
			}
			select {
			case <-input.exited:
			default:
				t.Error("Turn returned before the permission reply write exited")
			}
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("Turn remained blocked writing the cancelled permission reply after TotalTurnDeadline while the pipe reader was open")
		}
	})
}
