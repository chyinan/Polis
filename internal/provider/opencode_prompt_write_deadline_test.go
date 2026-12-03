package provider

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"polis/internal/codex"
	"polis/internal/runner"
)

type observedOpenCodePromptWriter struct {
	*io.PipeWriter
	entered chan struct{}
	exited  chan struct{}
}

func (w *observedOpenCodePromptWriter) Write(p []byte) (int, error) {
	close(w.entered)
	defer close(w.exited)
	return w.PipeWriter.Write(p)
}

func TestOpenCodeTurnDeadlineInterruptsBlockedPromptWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		input := &observedOpenCodePromptWriter{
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
			messages: make(chan acpMessage),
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

		guard := time.NewTimer(2 * policy.TotalTurnDeadline)
		defer guard.Stop()
		select {
		case <-input.entered:
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("Turn did not enter the stdin write")
		}

		select {
		case got := <-done:
			if !errors.Is(got.err, context.DeadlineExceeded) || got.result.TurnCompleted {
				t.Errorf("Turn returned error %v and TurnCompleted = %t, want DeadlineExceeded and an incomplete turn", got.err, got.result.TurnCompleted)
			}
			select {
			case <-input.exited:
			default:
				t.Error("Turn returned before the stdin Write exited")
			}
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("Turn remained blocked writing to stdin after TotalTurnDeadline while the pipe reader was open")
		}
	})
}
