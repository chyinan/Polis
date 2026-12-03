package provider

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestOpenCodeSessionStopClosesOutputPipes(t *testing.T) {
	t.Setenv("POLIS_OPENCODE_BINARY", "/bin/true")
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

	process := session.Process()
	sessionID, pid := process.Identity()
	stdout, stderr := process.Out, process.Err
	defer stdout.Close()
	defer stderr.Close()

	proof, err := session.Stop(ctx)
	if err != nil || !proof.For(sessionID) || proof.PID() != pid {
		t.Fatalf("Stop proof for session %q PID %d = %+v, %v", sessionID, pid, proof, err)
	}

	var buf [1]byte
	if _, err := stdout.Read(buf[:]); !errors.Is(err, os.ErrClosed) {
		t.Errorf("stdout read after Stop = %v, want %v", err, os.ErrClosed)
	}
	if _, err := stderr.Read(buf[:]); !errors.Is(err, os.ErrClosed) {
		t.Errorf("stderr read after Stop = %v, want %v", err, os.ErrClosed)
	}

	proof, err = session.Stop(ctx)
	if err != nil || !proof.For(sessionID) || proof.PID() != pid {
		t.Fatalf("repeated Stop proof for session %q PID %d = %+v, %v", sessionID, pid, proof, err)
	}
}
