package codex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"polis/internal/runner"
)

type observedToolResultWriter struct {
	*io.PipeWriter
	entered chan struct{}
	exited  chan struct{}
}

func (w *observedToolResultWriter) Write(p []byte) (int, error) {
	var msg Message
	if json.Unmarshal(p, &msg) == nil && string(msg.ID) == "99" {
		close(w.entered)
		defer close(w.exited)
	}
	return w.PipeWriter.Write(p)
}

func TestTurnDeadlineInterruptsBlockedToolResultWrite(t *testing.T) {
	log, err := os.Create(filepath.Join(t.TempDir(), "protocol.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		input := &observedToolResultWriter{
			PipeWriter: writer,
			entered:    make(chan struct{}),
			exited:     make(chan struct{}),
		}
		incoming := make(chan Message, 2)
		client := &Client{process: &runner.Process{In: input}, log: log, incoming: incoming}
		policy := DefaultTransportPolicy()
		policy.TotalTurnDeadline = time.Second

		startRead := make(chan error, 1)
		go func() {
			var start Message
			if err := json.NewDecoder(reader).Decode(&start); err != nil {
				startRead <- err
				return
			}
			if start.Method != "turn/start" || len(start.ID) == 0 || string(start.ID) == "99" {
				startRead <- errors.New("expected turn/start with a distinct request ID")
				return
			}
			incoming <- Message{ID: start.ID, Result: json.RawMessage(`{"turn":{"id":"turn"}}`)}
			incoming <- Message{ID: json.RawMessage("99"), Method: "item/tool/call", Params: json.RawMessage(
				`{"threadId":"thread","turnId":"turn","callId":"read","tool":"polis_workspace_read","arguments":{}}`)}
			startRead <- nil
		}()

		type outcome struct {
			result TurnResult
			err    error
			calls  int
		}
		done := make(chan outcome, 1)
		guard := time.NewTimer(2 * time.Second)
		defer guard.Stop()
		go func() {
			calls := 0
			result, err := client.TurnWithOptions(context.Background(), "thread", "low", "Read workspace", TurnOptions{Policy: &policy},
				func(name, id string, args json.RawMessage) (json.RawMessage, bool) {
					calls++
					if name != "workspace_read" || id != "read" || string(args) != "{}" {
						t.Errorf("unexpected handler invocation: %s %s %s", name, id, args)
					}
					return json.RawMessage(`{"data":"workspace"}`), false
				})
			done <- outcome{result, err, calls}
		}()

		if err := <-startRead; err != nil {
			t.Fatal(err)
		}
		select {
		case <-input.entered:
		case got := <-done:
			t.Fatalf("turn returned before writing the tool result: %v", got.err)
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("turn did not enter the tool result write")
		}

		select {
		case got := <-done:
			if !errors.Is(got.err, context.DeadlineExceeded) {
				t.Errorf("turn returned %v, want context deadline exceeded", got.err)
			}
			if got.result.State == "completed" {
				t.Error("turn completed without a completion notification")
			}
			if got.calls != 1 {
				t.Errorf("handler executed %d times, want 1", got.calls)
			}
			select {
			case <-input.exited:
			default:
				t.Error("turn returned before the tool result Write exited")
			}
		case <-guard.C:
			_ = reader.Close()
			<-done
			t.Fatal("turn remained blocked writing the tool result after the total turn deadline while the pipe reader was open")
		}
	})
}
