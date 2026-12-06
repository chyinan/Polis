package runner

import (
	"errors"
	"testing"
)

func TestStartWithWorkingDirClassifiesMissingPATHExecutable(t *testing.T) {
	workingDir := t.TempDir()
	t.Setenv("PATH", workingDir)

	process, err := StartWithWorkingDir("missing-executable", []string{"polis-test-missing-launcher-26a1c3a9"}, nil, workingDir)
	if process != nil {
		t.Fatal("expected a nil process for a missing PATH executable")
	}
	var failure *LaunchFailure
	if !errors.As(err, &failure) {
		t.Fatalf("expected *LaunchFailure, got %T: %v", err, err)
	}
	if failure.Phase != LaunchPhaseProcessCreate {
		t.Errorf("phase = %q, want %q", failure.Phase, LaunchPhaseProcessCreate)
	}
	if failure.ReasonCode != LaunchReasonExecutableMissing {
		t.Errorf("reason code = %q, want %q", failure.ReasonCode, LaunchReasonExecutableMissing)
	}
	if failure.ProcessCreated || failure.PIDPresent {
		t.Errorf("expected no process or PID, got processCreated=%t pidPresent=%t", failure.ProcessCreated, failure.PIDPresent)
	}
}
