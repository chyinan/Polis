package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"polis/internal/codex"
)

// Starts the installed CLI with an empty, isolated credential file. The native
// thread acknowledgement confirms both selections before any model turn.
func TestCodexEmployeeThreadUsesAssignedModelAndEffort(t *testing.T) {
	binary := os.Getenv("POLIS_TEST_CODEX_BINARY")
	if binary == "" {
		t.Skip("set POLIS_TEST_CODEX_BINARY to a local Codex app-server")
	}
	root := t.TempDir()
	authPath := filepath.Join(root, "auth.json")
	if err := os.WriteFile(authPath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	evidenceDir := filepath.Join(root, "evidence")
	company := NewCodexRuntime(CodexRuntimeConfig{
		Binary: binary, Root: root, EvidenceRoot: evidenceDir, AuthFile: authPath,
		Model: "gpt-6-luna", Effort: "medium", TransportPolicy: codex.DefaultTransportPolicy(), ToolCallLimit: 16,
	})
	for _, tc := range []struct{ name, selection, model, effort string }{
		{"assigned", "codex:gpt-6.1-sol#high", "gpt-6.1-sol", "high"},
		{"inherited", "company-default", "gpt-6-luna", "medium"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			r, err := EmployeeRuntime(company, tc.selection, nil)
			if err != nil {
				t.Fatal(err)
			}
			profile := r.ExecutionProfile()
			auth := validProviderExecutionAuthorization(profile.Model, r.Mode(), profile.Purpose, profile.ExecutionEnvelope)
			auth.SessionID, auth.Profile, auth.Effort = tc.name, profile.Profile, profile.Effort
			reservation, err := r.Reserve(ctx, auth)
			if err != nil {
				t.Fatal(err)
			}
			defer r.CloseReservation(context.Background(), reservation, "finished")
			session, err := r.Start(ctx, SessionStartOptions{
				SessionID: auth.SessionID, MissionID: auth.MissionID, TaskID: auth.TaskID,
				Model: profile.Model, Effort: profile.Effort, Profile: profile.Profile, ToolSurface: r.ToolSurface(),
			})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Stop(context.Background())
			if err = session.Initialize(ctx, profile.TransportPolicy); err != nil {
				t.Fatal(err)
			}
			if _, err = session.StartThread(ctx, ThreadStartOptions{Model: profile.Model, Effort: profile.Effort, Tools: r.ToolSurface().Tools}); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(filepath.Join(evidenceDir, tc.name, "protocol.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			threadStarts := 0
			lines := bufio.NewScanner(file)
			lines.Buffer(make([]byte, 4096), 1<<20)
			for lines.Scan() {
				var entry struct {
					Direction string
					Data      struct {
						Method string
						Params struct {
							Model  string
							Config struct {
								Effort string `json:"model_reasoning_effort"`
							}
						}
					}
				}
				if err := json.Unmarshal(lines.Bytes(), &entry); err != nil {
					t.Fatal(err)
				}
				if entry.Direction != "send" {
					continue
				}
				switch entry.Data.Method {
				case "turn/start":
					t.Fatal("unexpected model turn during offline selection check")
				case "thread/start":
					threadStarts++
					if entry.Data.Params.Model != tc.model || entry.Data.Params.Config.Effort != tc.effort {
						t.Fatalf("native request used %q/%q, want %q/%q", entry.Data.Params.Model, entry.Data.Params.Config.Effort, tc.model, tc.effort)
					}
				}
			}
			if lines.Err() != nil || threadStarts != 1 {
				t.Fatalf("expected one thread start, got %d: %v", threadStarts, lines.Err())
			}
		})
	}
}
