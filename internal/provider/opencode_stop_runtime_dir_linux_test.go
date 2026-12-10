package provider

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenCodeSessionStopRemovesRuntimeDirectoryWithChildFiles(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-opencode.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n: > leftover; exec cat >/dev/null\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLIS_OPENCODE_BINARY", script)
	rt := NewOpenCodeRuntime("openai/gpt-6-luna", "max", 16)
	profile, surface := rt.ExecutionProfile(), rt.ToolSurface()
	auth := validProviderExecutionAuthorization(profile.Model, rt.Mode(), profile.Purpose, profile.ExecutionEnvelope)
	auth.Effort, auth.Profile = profile.Effort, profile.Profile
	auth.ToolSurfaceDigest, auth.ToolSurfaceQualification = surface.ManifestDigest, profile.ToolSurfaceQualification
	auth.ToolCount, auth.AggregateSchemaBytes, auth.AggregateSchemaDigest = surface.ToolCount, surface.AggregateSchemaBytes, surface.AggregateSchemaDigest

	ctx := context.Background()
	if _, err := rt.Reserve(ctx, auth); err != nil {
		t.Fatal(err)
	}
	session, err := rt.Start(ctx, SessionStartOptions{
		SessionID: auth.SessionID, TaskID: auth.TaskID, MissionID: auth.MissionID,
		Effort: auth.Effort, Model: auth.Model, Profile: auth.Profile, ToolSurface: surface,
	})
	if err != nil {
		t.Fatal(err)
	}
	oc, ok := session.(*openCodeSession)
	if !ok {
		t.Fatalf("session type = %T, want *openCodeSession", session)
	}
	dir := oc.dir
	t.Cleanup(func() {
		_, _ = session.Stop(context.Background())
		_ = os.RemoveAll(dir)
	})

	leftover := filepath.Join(dir, "leftover")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(leftover); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("child did not create %s within 5s", leftover)
		}
		time.Sleep(20 * time.Millisecond)
	}

	process := session.Process()
	sessionID, pid := process.Identity()
	proof, err := session.Stop(ctx)
	if err != nil || !proof.For(sessionID) || proof.PID() != pid {
		t.Fatalf("Stop proof for session %q PID %d = %+v, %v", sessionID, pid, proof, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("runtime directory %s after Stop: stat err = %v, want not exist", dir, err)
	}

	proof, err = session.Stop(ctx)
	if err != nil || !proof.For(sessionID) || proof.PID() != pid {
		t.Fatalf("repeated Stop proof for session %q PID %d = %+v, %v", sessionID, pid, proof, err)
	}
}
