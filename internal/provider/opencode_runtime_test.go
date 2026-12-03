package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestOpenCodeBridgeScopesAndReplaysCalls(t *testing.T) {
	b, err := serveOpenCodeTools(ProductToolSurface(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer b.server.Close()
	n := 0
	b.setHandler(func(name, id string, args json.RawMessage) (json.RawMessage, bool) {
		n++
		if name != "work_current" {
			t.Fatalf("unexpected tool %s", name)
		}
		return json.RawMessage(`{"data":{"task":"mine"}}`), false
	})
	call := func(id int, name, token string) int {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": map[string]any{}}})
		req, err := http.NewRequest("POST", b.endpoint, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return resp.StatusCode
		}
		var result struct{ Error *struct{ Code int } }
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Error != nil {
			return result.Error.Code
		}
		return 200
	}
	if call(1, "work_current", "wrong") != 401 || call(1, "work_current", b.token) != 200 || call(1, "work_current", b.token) != 200 || call(1, "context_read", b.token) != -32602 || call(2, "work_current", b.token) != -32602 || n != 1 {
		t.Fatalf("expected exactly one authorized call; got %d", n)
	}
}

func TestLocalOpenCodeACPBindings(t *testing.T) {
	if os.Getenv("POLIS_TEST_OPENCODE") != "1" {
		t.Skip("local OpenCode 2 with openai/gpt-6-luna required")
	}
	product := NewOpenCodeRuntime("openai/gpt-6-luna", "max", 16)
	repair, err := MaintenanceRuntime(product, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range []Runtime{product, repair} {
		t.Run(rt.ExecutionProfile().Purpose, func(t *testing.T) { checkLocalOpenCodeSession(t, rt) })
	}
}

func checkLocalOpenCodeSession(t *testing.T, rt Runtime) {
	t.Helper()
	profile, surface := rt.ExecutionProfile(), rt.ToolSurface()
	auth := validProviderExecutionAuthorization(profile.Model, rt.Mode(), profile.Purpose, profile.ExecutionEnvelope)
	auth.Effort, auth.Profile = profile.Effort, profile.Profile
	auth.ToolSurfaceDigest, auth.ToolSurfaceQualification = surface.ManifestDigest, profile.ToolSurfaceQualification
	auth.ToolCount, auth.AggregateSchemaBytes, auth.AggregateSchemaDigest = surface.ToolCount, surface.AggregateSchemaBytes, surface.AggregateSchemaDigest
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := rt.Reserve(ctx, auth)
	if err != nil {
		t.Fatal(err)
	}
	s, err := rt.Start(ctx, SessionStartOptions{SessionID: auth.SessionID, TaskID: auth.TaskID, MissionID: auth.MissionID, Effort: auth.Effort, Model: auth.Model, Profile: auth.Profile, ToolSurface: surface})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		proof, err := s.Stop(context.Background())
		if err != nil || !proof.For(auth.SessionID) {
			t.Errorf("stop: %+v / %v", proof, err)
		}
	}()
	if err = s.Initialize(ctx, profile.TransportPolicy); err != nil {
		t.Fatal(err)
	}
	sid, err := s.StartThread(ctx, ThreadStartOptions{Model: auth.Model, Effort: auth.Effort, Tools: surface.Tools})
	if err != nil || sid == "" {
		t.Fatalf("create OpenCode session: %q, %v", sid, err)
	}
}
