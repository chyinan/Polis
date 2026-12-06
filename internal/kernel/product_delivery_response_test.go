package kernel

import (
	"errors"
	"strings"
	"testing"

	"polis/internal/core"
)

func TestProductTaskSubmitReportsCommittedResponseFailure(t *testing.T) {
	cause := errors.New("readback unavailable")
	response, code := productDeliveryCodeRejection(productDeliveryPhaseError{phase: "response", err: cause})
	if code != core.Integrity || response.ReasonCode != "delivery_response_unavailable" || response.TransactionOutcome != "committed" {
		t.Errorf("response failure = (%s, %s, %s), want (%s, delivery_response_unavailable, committed)", code, response.ReasonCode, response.TransactionOutcome, core.Integrity)
	}
	summary := strings.ToLower(response.ActionableSummary)
	for _, phrase := range []string{"delivery has already committed", "retry the same task_submit request", "retrieve the original delivery result"} {
		if !strings.Contains(summary, phrase) {
			t.Errorf("response summary %q is missing %q", response.ActionableSummary, phrase)
		}
	}

	publication, code := productDeliveryCodeRejection(productDeliveryPhaseError{phase: "publication", err: cause})
	if code != core.Integrity || publication.ReasonCode != "artifact_publication_failed" || publication.TransactionOutcome != "not_started" {
		t.Errorf("publication failure = (%s, %s, %s), want (%s, artifact_publication_failed, not_started)", code, publication.ReasonCode, publication.TransactionOutcome, core.Integrity)
	}
}
