package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"polis/internal/runner"
)

// Uses the installed app-server but serves every model response on loopback.
// The test controls when an independent job completes and can inspect the
// *first* actual model request after compaction, including the message roles.
func TestNativeCompactionResumesPendingJob(t *testing.T) {
	binary := os.Getenv("POLIS_TEST_CODEX_BINARY")
	if binary == "" {
		t.Skip("set POLIS_TEST_CODEX_BINARY to a local Codex app-server")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if runtime.GOOS != "windows" {
		home = filepath.Join(home, "codex")
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		t.Cleanup(func() {
			// Windows may release handles to the isolated Codex home shortly
			// after app-server and its hook shell exit.
			deadline := time.Now().Add(5 * time.Second)
			for {
				err := os.RemoveAll(home)
				if err == nil {
					return
				}
				if time.Now().After(deadline) {
					t.Errorf("clean isolated Codex home: %v", err)
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
	r, err := NewCompactionRecovery(home, "task-test")
	if err != nil {
		t.Fatal(err)
	}
	r.nativeHome = home
	if runtime.GOOS != "windows" {
		r.cwd = filepath.Join(root, "work")
		if err := os.Mkdir(r.cwd, 0700); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	step := 0
	inspected := false
	var problem string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if req.URL.Path != "/v1/responses" {
			http.NotFound(w, req)
			return
		}
		var prompt struct {
			Input []struct {
				Role, Type, Output string
				Content            []struct{ Text string }
			}
		}
		if err := json.NewDecoder(req.Body).Decode(&prompt); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		input, _ := json.Marshal(prompt.Input)
		step++
		var item map[string]any
		call := func(name string) map[string]any {
			return map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call-%d", step), "name": "polis_" + name, "arguments": "{}"}
		}
		message := func(text string) map[string]any {
			return map[string]any{"type": "message", "id": fmt.Sprintf("msg_%d", step), "role": "assistant", "content": []any{map[string]string{"type": "output_text", "text": text}}}
		}
		switch step {
		case 1:
			item = call("mcp_call")
		case 2:
			// Deliberately lose the in-flight job in the model's summary.
			item = message("The operator originally asked about yesterday's task.")
		case 3:
			hasHook := false
			for _, entry := range prompt.Input {
				for _, part := range entry.Content {
					if entry.Role == "developer" && strings.Contains(part.Text, resumeInstruction) && strings.Contains(part.Text, "mcp_call returned") {
						hasHook = true
					}
				}
			}
			if !hasHook {
				problem = "first continuation lacked the synchronous runtime handoff"
				item = message("Reply to yesterday's request.")
			} else {
				inspected = true
				item = call("work_current")
			}
		case 4:
			if !strings.Contains(string(input), "job-184") || !strings.Contains(string(input), "compaction_recovery") || !strings.Contains(string(input), "test result available") {
				problem = "recovery read lacked the pending job and current result"
			}
			item = message("Continue job-184 with the returned result.")
		default:
			item = message("End.")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(name string, fields map[string]any) {
			fields["type"] = name
			data, _ := json.Marshal(fields)
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		id := fmt.Sprintf("resp_%d", step)
		emit("response.created", map[string]any{"response": map[string]string{"id": id}})
		for _, name := range []string{"response.output_item.added", "response.output_item.done"} {
			emit(name, map[string]any{"output_index": 0, "item": item})
		}
		inputTokens := 100
		if step == 1 {
			inputTokens = 50000
		}
		emit("response.completed", map[string]any{"response": map[string]any{"id": id, "status": "completed", "output": []any{item}, "usage": map[string]int{"input_tokens": inputTokens, "output_tokens": 10, "total_tokens": inputTokens + 10}}})
	}))
	defer model.Close()
	config := fmt.Sprintf("model='gpt-6-luna'\nmodel_provider='loopback'\nmodel_auto_compact_token_limit=35000\nmodel_context_window=100000\n[features]\nhooks=true\n[model_providers.loopback]\nname='loopback'\nbase_url='%s/v1'\nwire_api='responses'\nsupports_websockets=false\nrequest_max_retries=0\nstream_max_retries=0\n", model.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	// Spawn only the selected local binary. No API key or host auth file needed.
	env := runner.NativeEnvironment(home)
	process, err := runner.Start("compaction-test", []string{binary, "app-server", "--stdio"}, env)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Stop()
	evidence := t.TempDir()
	client, err := NewWithModelAndVersion(process, evidence, "gpt-6-luna", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = process.In.Close()
		done := make(chan struct{})
		go func() { _ = process.WaitError(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		client.Close()
	}()
	client.UseCompactionRecovery(r)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	if err := client.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	thread, err := client.StartThreadWithTools(ctx, "medium", ProductEmployeeTools(), "Continue the assigned job.")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	_, err = client.TurnWithOptions(ctx, thread, "medium", "Original request from yesterday.", TurnOptions{CompactionState: func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{"checkpoint":"test result available"}`), nil
	}}, func(name, id string, raw json.RawMessage) (json.RawMessage, bool) {
		calls = append(calls, name)
		if name == "mcp_call" {
			return json.RawMessage(`{"data":{"id":"receipt-184","outcome":"completed","resultJson":{"job_id":"job-184","state":"running"}}}`), false
		}
		return json.RawMessage(`{"data":{"task":"task-test"}}`), false
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if problem != "" || !inspected || len(calls) != 2 || calls[0] != "mcp_call" || calls[1] != "work_current" {
		data, _ := os.ReadFile(filepath.Join(evidence, "protocol.jsonl"))
		for _, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, `"method":"hook/`) {
				t.Log(line)
			}
		}
		t.Fatalf("native requests=%d, calls=%v, synchronous=%t, problem=%s", step, calls, r.synchronous, problem)
	}
	t.Logf("native auto-compaction: first resumed request contained developer handoff; actual tool sequence %v", calls)
}

func TestLegacyCompactionOnlyRestoresMatchingTurnOnce(t *testing.T) {
	c, stop := r03aProtocolClient(t, "legacy_compaction")
	defer stop()
	r, err := NewCompactionRecovery(t.TempDir(), "task-test")
	if err != nil {
		t.Fatal(err)
	}
	c.UseCompactionRecovery(r)
	start := c.nextID
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result, err := c.TurnWithOptions(ctx, r03aFixtureThread, "medium", "keep working", TurnOptions{}, nil)
	if err != nil || result.State != "completed" || !r.pending || c.nextID-start != 2 {
		t.Fatalf("status=%s pending=%v requests=%d err=%v", result.State, r.pending, c.nextID-start, err)
	}
	raw, err := os.ReadFile(c.log.Name())
	if err != nil {
		t.Fatal(err)
	}
	var notices int
	for _, line := range strings.Split(string(raw), "\n") {
		var entry struct {
			Direction string
			Data      struct{ Thread, Turn string }
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Direction == "polis_compaction" {
			notices++
			if entry.Data.Thread != r03aFixtureThread || entry.Data.Turn != r03aFixtureTurn {
				t.Fatal("foreign notification recorded")
			}
		}
	}
	if notices != 1 {
		t.Fatalf("recorded %d compactions", notices)
	}
}
