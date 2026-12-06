package codex

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"polis/internal/runner"
)

type observedTurnStartWriter struct {
	*io.PipeWriter
	entered chan struct{}
	exited  chan struct{}
}

func (w *observedTurnStartWriter) Write(p []byte) (int, error) {
	close(w.entered)
	defer close(w.exited)
	return w.PipeWriter.Write(p)
}

func TestTurnStartAcknowledgementDeadlineInterruptsBlockedWrite(t *testing.T) {
	log, err := os.Create(filepath.Join(t.TempDir(), "protocol.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		input := &observedTurnStartWriter{
			PipeWriter: writer,
			entered:    make(chan struct{}),
			exited:     make(chan struct{}),
		}
		client := &Client{process: &runner.Process{In: input}, log: log}
		policy := DefaultTransportPolicy()
		policy.StartAcknowledgement = time.Second
		type outcome struct {
			result TurnResult
			err    error
		}
		done := make(chan outcome, 1)
		guard := time.NewTimer(2 * time.Second)
		defer guard.Stop()
		go func() {
			result, err := client.TurnWithOptions(context.Background(), "employee-thread", "low", "Read the assignment", TurnOptions{Policy: &policy}, nil)
			done <- outcome{result, err}
		}()

		select {
		case <-input.entered:
		case got := <-done:
			t.Fatalf("turn returned before writing to stdin: %v", got.err)
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("turn did not enter the stdin write")
		}

		select {
		case got := <-done:
			if !errors.Is(got.err, context.DeadlineExceeded) || !strings.Contains(got.err.Error(), "start_ack_deadline_exceeded") {
				t.Errorf("turn returned %v, want a start acknowledgement deadline error", got.err)
			}
			if got.result.State == "completed" {
				t.Error("turn completed without a start acknowledgement")
			}
			select {
			case <-input.exited:
			default:
				t.Error("turn returned before the stdin Write exited")
			}
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("turn remained blocked writing to stdin after the start acknowledgement deadline while the pipe reader was open")
		}
	})
}
