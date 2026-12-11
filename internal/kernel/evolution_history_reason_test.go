package kernel

import (
	"strings"
	"testing"
)

func TestEvolutionHistoryDigestUsesSummaryReasonWhenStarted(t *testing.T) {
	records := make([]evolutionRecord, 3)
	for i := range records {
		records[i] = evolutionRecord{Status: "failed", Reason: "started", Summary: "worker_blocked"}
		records[i].Reason = evolutionRecordReason(records[i].Reason, records[i].Summary)
	}
	got := evolutionHistoryDigest(records)
	for _, want := range []string{"worker_blocked×3", "连续 3 轮因 worker_blocked"} {
		if !strings.Contains(got, want) {
			t.Fatalf("digest missing %q: %s", want, got)
		}
	}
	for _, bad := range []string{"started×", "因 started"} {
		if strings.Contains(got, bad) {
			t.Fatalf("digest must not contain %q: %s", bad, got)
		}
	}
}

func TestEvolutionRecordReasonKeepsRealReason(t *testing.T) {
	if got := evolutionRecordReason("ineligible_change", "worker_blocked"); got != "ineligible_change" {
		t.Fatalf("real reason must be kept, got %q", got)
	}
	if got := evolutionRecordReason("started", "员工回合多次中断，本轮已关闭"); got != "started" {
		t.Fatalf("long Chinese summary must keep started, got %q", got)
	}
	if got := evolutionRecordReason("  ", " worker_blocked \n"); got != "worker_blocked" {
		t.Fatalf("blank reason must use trimmed summary code, got %q", got)
	}
	if got := evolutionRecordReason("queued", "worker_blocked"); got != "worker_blocked" {
		t.Fatalf("queued must use summary code, got %q", got)
	}
}
