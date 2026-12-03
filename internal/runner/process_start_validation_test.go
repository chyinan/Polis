package runner

import (
	"errors"
	"testing"
)

func TestStartWithLaunchSpecRejectsEmptyCommand(t *testing.T) {
	tests := []struct {
		name string
		spec ProcessLaunchSpec
	}{
		{name: "zero_value", spec: ProcessLaunchSpec{}},
		{name: "blank_command", spec: ProcessLaunchSpec{Argv: []string{" \t "}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			process, err := StartWithLaunchSpec("test-employee", tt.spec)
			if process != nil {
				t.Fatal("expected nil process")
			}
			var failure *LaunchFailure
			if !errors.As(err, &failure) {
				t.Fatalf("expected LaunchFailure, got %v", err)
			}
			if failure.Phase != LaunchPhaseValidate || failure.ReasonCode != LaunchReasonInvalidArgument {
				t.Fatalf("expected validate/invalid_argument, got %s/%s", failure.Phase, failure.ReasonCode)
			}
		})
	}
}
