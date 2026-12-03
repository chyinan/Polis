package runner

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStartWithLaunchSpecRejectsRegularFileWorkingDirectory(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workingDirectory := filepath.Join(t.TempDir(), "regular-file")
	if err := os.WriteFile(workingDirectory, nil, 0600); err != nil {
		t.Fatal(err)
	}

	process, err := StartWithLaunchSpec("test-employee", ProcessLaunchSpec{
		Argv:             []string{executable},
		WorkingDirectory: workingDirectory,
	})
	if process != nil {
		t.Fatal("expected nil process")
	}
	var failure *LaunchFailure
	if !errors.As(err, &failure) {
		t.Fatalf("expected LaunchFailure, got %v", err)
	}
	if failure.Phase != LaunchPhaseWorkingDirectory || failure.ReasonCode != LaunchReasonInvalidArgument {
		t.Fatalf("expected working_directory/invalid_argument, got %s/%s", failure.Phase, failure.ReasonCode)
	}
	if failure.ProcessCreated || failure.PIDPresent {
		t.Fatalf("expected no process or PID, got ProcessCreated=%t PIDPresent=%t", failure.ProcessCreated, failure.PIDPresent)
	}
}
