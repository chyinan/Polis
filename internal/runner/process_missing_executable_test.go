package runner

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestStartMissingExecutableWithExistingWorkingDirectory(t *testing.T) {
	workingDir := t.TempDir()
	executable, err := filepath.Abs(filepath.Join(workingDir, "missing-provider.exe"))
	if err != nil {
		t.Fatal(err)
	}
	process, err := StartWithWorkingDir("missing-executable", []string{executable}, nil, workingDir)
	if process != nil {
		t.Fatal("expected a nil process for a missing executable")
	}
	var failure *LaunchFailure
	if !errors.As(err, &failure) {
		t.Fatalf("expected *LaunchFailure, got %T: %v", err, err)
	}
	if failure.Phase != LaunchPhaseProcessCreate || failure.ReasonCode != LaunchReasonExecutableMissing ||
		failure.ProcessCreated || failure.PIDPresent {
		t.Fatalf("expected phase=%s reason=%s with no process or PID, got phase=%s reason=%s processCreated=%t pidPresent=%t",
			LaunchPhaseProcessCreate, LaunchReasonExecutableMissing, failure.Phase, failure.ReasonCode,
			failure.ProcessCreated, failure.PIDPresent)
	}
}
