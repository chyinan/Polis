// pattern: Functional Core
package kernel

import (
	"strings"
	"testing"
)

func TestNoSubmitRetryPolicyProductTaskNamesTaskSubmit(t *testing.T) {
	for _, providerFailed := range []bool{false, true} {
		_, note, _ := noSubmitRetryPolicy(providerFailed, false)
		if !strings.Contains(note, "task_submit") || !strings.Contains(note, "workspace_check") {
			t.Fatalf("providerFailed=%v: note must name workspace_check and task_submit: %q", providerFailed, note)
		}
		if strings.Contains(note, "repository_verify") {
			t.Fatalf("providerFailed=%v: product note must not mention repository_verify: %q", providerFailed, note)
		}
	}
}

func TestNoSubmitRetryPolicyMaintenanceEngineerKeepsVerify(t *testing.T) {
	for _, providerFailed := range []bool{false, true} {
		_, note, _ := noSubmitRetryPolicy(providerFailed, true)
		if !strings.Contains(note, "repository_verify") {
			t.Fatalf("providerFailed=%v: engineer note must name repository_verify: %q", providerFailed, note)
		}
	}
}

func TestNoSubmitRetryPolicyKeepsMarkersAndLimits(t *testing.T) {
	if noSubmitRetryMarker != "[auto-retry:no-submit]" || noSubmitRetryLimit != 2 {
		t.Fatalf("no-submit constants changed: %q %d", noSubmitRetryMarker, noSubmitRetryLimit)
	}
	if providerRetryMarker != "[auto-retry:provider-failure]" || providerRetryLimit != 10 {
		t.Fatalf("provider constants changed: %q %d", providerRetryMarker, providerRetryLimit)
	}
	for _, engineer := range []bool{false, true} {
		marker, _, limit := noSubmitRetryPolicy(false, engineer)
		if marker != noSubmitRetryMarker {
			t.Fatalf("engineer=%v: no-submit marker=%q", engineer, marker)
		}
		if limit != noSubmitRetryLimit {
			t.Fatalf("engineer=%v: no-submit limit=%d", engineer, limit)
		}
		marker, _, limit = noSubmitRetryPolicy(true, engineer)
		if marker != providerRetryMarker {
			t.Fatalf("engineer=%v: provider marker=%q", engineer, marker)
		}
		if limit != providerRetryLimit {
			t.Fatalf("engineer=%v: provider limit=%d", engineer, limit)
		}
	}
}
