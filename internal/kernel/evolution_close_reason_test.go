package kernel

import "testing"

func TestEvolutionCloseAllowedRepeatedReviewDiscardsPassedCandidate(t *testing.T) {
	for _, status := range []string{"candidate", "approved"} {
		if !evolutionCloseAllowedFor(status, true, "review_repeated") {
			t.Fatalf("review_repeated must discard passed %s candidate", status)
		}
	}
}

func TestEvolutionCloseAllowedWorkerFaultKeepsPassedCandidate(t *testing.T) {
	for _, reason := range []string{"worker_blocked", "manager_unavailable", ""} {
		if evolutionCloseAllowedFor("candidate", true, reason) {
			t.Fatalf("reason %q must keep passed candidate", reason)
		}
	}
	if !evolutionCloseAllowedFor("failed", false, "worker_blocked") {
		t.Fatal("unpassed failed case may be closed")
	}
	if !evolutionCloseAllowedFor("verification_failed", false, "worker_blocked") {
		t.Fatal("unpassed verification_failed case may be closed")
	}
}

func TestEvolutionCloseDecisionTable(t *testing.T) {
	statuses := []string{"queued", "candidate", "approved", "verification_failed", "failed"}
	reasons := []string{"", "worker_blocked", "manager_unavailable", "review_repeated"}
	for _, status := range statuses {
		for _, passed := range []bool{false, true} {
			for _, reason := range reasons {
				want := reason == "review_repeated" || !((status == "candidate" || status == "approved") && passed)
				if got := evolutionCloseAllowedFor(status, passed, reason); got != want {
					t.Fatalf("evolutionCloseAllowedFor(%q,%v,%q)=%v want %v", status, passed, reason, got, want)
				}
			}
		}
	}
}
