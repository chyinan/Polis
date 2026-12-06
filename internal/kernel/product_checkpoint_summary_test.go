package kernel

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProductCheckpointSummaryUnicodeLimit(t *testing.T) {
	parseInput := func(t *testing.T, summary string) []byte {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"kind": "qualified", "summary": summary, "facts": []string{"all required text is present"},
			"decisions": []string{"publish the validated workspace"}, "rejected": []string{},
			"evidence_refs": []map[string]string{{"receipt_id": "check-receipt-1", "proves": "workspace_check_pass"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	t.Run("512", func(t *testing.T) {
		summary := strings.Repeat("验", 512)
		checkpoint, rejection, code := parseProductCheckpointRequest(parseInput(t, summary))
		if code != "" || rejection.ReasonCode != "" {
			t.Fatalf("512-character summary rejected: code=%q reason=%q field=%q", code, rejection.ReasonCode, rejection.FailingField)
		}
		if checkpoint.Summary != summary {
			t.Fatal("parsed summary differs from input")
		}
		if len(checkpoint.EvidenceRefs) != 1 || checkpoint.EvidenceRefs[0] != "check-receipt-1" {
			t.Fatalf("unexpected receipt IDs: %q", checkpoint.EvidenceRefs)
		}
	})

	t.Run("513", func(t *testing.T) {
		_, rejection, code := parseProductCheckpointRequest(parseInput(t, strings.Repeat("验", 513)))
		if code != "MALFORMED_INPUT" || rejection.ReasonCode != "invalid_field_value" || rejection.FailingField != "summary" {
			t.Fatalf("unexpected rejection for 513-character summary: code=%q reason=%q field=%q", code, rejection.ReasonCode, rejection.FailingField)
		}
	})
}
