package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"polis/internal/codex"
	"polis/internal/runner"
)

func TestCodexEmployeeThreadStartHonorsAcknowledgementDeadline(t *testing.T) {
	const peerMarker = "POLIS_CODEX_THREAD_DEADLINE_PEER"
	if marker := os.Getenv(peerMarker); marker != "" {
		serveCodexThreadWithoutAcknowledgement(t, marker)
		return
	}

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "thread-start-received")
	process, err := runner.Start("codex-thread-deadline", []string{
		binary, "-test.run=^TestCodexEmployeeThreadStartHonorsAcknowledgementDeadline$",
	}, append(os.Environ(), peerMarker+"="+marker))
	if err != nil {
		t.Fatal(err)
	}
	client, err := codex.NewWithModelAndVersion(process, t.TempDir(), "test-model", "")
	if err != nil {
		_, _ = process.Stop()
		t.Fatal(err)
	}
	defer client.Close()

	policy := codex.DefaultTransportPolicy()
	policy.StartAcknowledgement = 250 * time.Millisecond
	session := &codexSession{client: client, process: process, config: CodexRuntimeConfig{TransportPolicy: policy}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := session.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}

	type result struct {
		id  string
		err error
	}
	done := make(chan result, 1)
	guard := time.NewTimer(3 * time.Second)
	defer guard.Stop()
	go func() {
		id, err := session.StartThread(ctx, ThreadStartOptions{Effort: "medium"})
		done <- result{id: id, err: err}
	}()

	select {
	case got := <-done:
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("stdio peer did not read thread/start: %v", err)
		}
		if got.id != "" || !errors.Is(got.err, context.DeadlineExceeded) || ctx.Err() != nil {
			t.Fatalf("StartThread = (%q, %v), parent error = %v; want empty ID and deadline exceeded with an active parent", got.id, got.err, ctx.Err())
		}
	case <-guard.C:
		cancel()
		<-done
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("stdio peer did not read thread/start: %v", err)
		}
		t.Fatal("thread/start was sent and the startup deadline elapsed, but StartThread still waits for acknowledgement")
	}
}

func serveCodexThreadWithoutAcknowledgement(t *testing.T, marker string) {
	t.Helper()
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		var request codex.Message
		if err := json.Unmarshal(lines.Bytes(), &request); err != nil {
			t.Fatal(err)
		}
		switch request.Method {
		case "initialize":
			if _, err := fmt.Fprintf(os.Stdout, "{\"id\":%s,\"result\":{}}\n", request.ID); err != nil {
				t.Fatal(err)
			}
		case "initialized":
		case "thread/start":
			if err := os.WriteFile(marker, nil, 0600); err != nil {
				t.Fatal(err)
			}
			// Keep both pipes open while waiting for the next input.
		default:
			t.Fatalf("unexpected method %q", request.Method)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
}
