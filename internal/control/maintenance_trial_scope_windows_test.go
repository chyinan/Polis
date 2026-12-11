package control

import (
	"errors"
	"strings"
	"testing"

	"polis/internal/core"
)

// An out-of-scope candidate must surface as its own permanent code instead
// of the retried trial_source_failed.
func TestTrialFailureReportsScopeStage(t *testing.T) {
	err := trialFailure([]byte("noise\nPOLIS_TRIAL_ERROR scope\n"))
	var failure core.ConflictError
	if !errors.As(err, &failure) || failure.CurrentState != "trial_scope_failed" || !strings.Contains(failure.Reason, "改动范围") {
		t.Fatalf("scope stage = %#v", err)
	}
	err = trialFailure([]byte("POLIS_TRIAL_ERROR source\n"))
	if !errors.As(err, &failure) || failure.CurrentState != "trial_source_failed" {
		t.Fatalf("source stage = %#v", err)
	}
}
