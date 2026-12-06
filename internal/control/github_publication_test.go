package control

import (
	"polis/internal/kernel"
	"strings"
	"testing"
)

func TestPublicationRequiresCompletePromotedChain(t *testing.T) {
	a, b, c := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	step := func(parent, sha string) kernel.MaintenanceCase {
		return kernel.MaintenanceCase{Status: "approved", IsEvolution: true, ReviewedCommit: sha, TrialStatus: "promoted", Evidence: kernel.MaintenanceCandidateEvidence{BaseCommit: parent, CandidateCommit: sha, Passed: true}}
	}
	cases := []kernel.MaintenanceCase{step(b, c), step(a, b)}
	chain, err := publicationChain(cases, a, c)
	if err != nil || len(chain) != 2 || chain[0].ReviewedCommit != b {
		t.Fatal(chain, err)
	}
	cases[1].TrialStatus = "failed"
	if _, err = publicationChain(cases, a, c); err == nil {
		t.Fatal("published through failed ancestor")
	}
}
