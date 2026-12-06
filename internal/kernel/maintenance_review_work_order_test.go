package kernel

import (
	"strings"
	"testing"
)

func TestReviewPromptPreservesCandidateMentionInWorkOrder(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	tools := &MaintenanceEmployeeTools{
		SupervisorPhase: "review",
		Case: MaintenanceCase{Evidence: MaintenanceCandidateEvidence{
			CandidateCommit: commit,
			Diff:            "diff --git a/example.go b/example.go",
			TestEvidence:    "verified tests",
		}},
	}
	note := "Review emp-backend's deliverable. Mission: Repair manager review\n" +
		"Preserve the complete work order.\n" +
		"Review the verified patch.\n" +
		"Work order: Update review formatting.\n" +
		"Candidate " + commit + " must preserve compatibility\n" +
		"Acceptance: Preserve every instruction before the final candidate line.\n" +
		"Candidate " + commit

	if prompt := tools.ReviewPrompt(note); !strings.HasPrefix(prompt, note+"\nPatch:\n") {
		t.Fatalf("review prompt did not preserve the complete handoff before the patch: %q", prompt)
	}
}
