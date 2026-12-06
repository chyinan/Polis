package kernel

import (
	"encoding/json"
	"strings"
	"testing"

	"polis/internal/core"
)

func TestProgressCheckpointNextActionUnicodeLimit(t *testing.T) {
	requestJSON := func(t *testing.T, nextAction string) []byte {
		t.Helper()
		raw, err := json.Marshal(productCheckpointRequest{
			Kind:      CheckpointProgress,
			Summary:   "Reviewed the checkpoint contract.",
			Facts:     []string{"The workspace check passed."},
			Decisions: []string{"Continue the review."},
			Rejected:  []string{},
			EvidenceRefs: []ProductCheckpointEvidenceRef{
				{ReceiptID: "receipt-1", Proves: "workspace_check_pass"},
			},
			NextAction: nextAction,
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	t.Run("accepts_512_characters", func(t *testing.T) {
		nextAction := strings.Repeat("查", 512)
		checkpoint, rejection, code := parseProductCheckpointRequest(requestJSON(t, nextAction))
		if code != "" {
			t.Fatalf("512-character next_action rejected: code=%q field=%q category=%q", code, rejection.FailingField, rejection.ActualCategory)
		}
		if checkpoint.NextAction != nextAction {
			t.Fatal("parsed next_action differs from the input")
		}
	})

	t.Run("rejects_513_characters", func(t *testing.T) {
		raw := requestJSON(t, strings.Repeat("查", 513))
		_, rejection, code := parseProductCheckpointRequest(raw)
		if code != core.Malformed || rejection.FailingField != "next_action" {
			t.Fatalf("513-character next_action: got code=%q field=%q, want code=%q field=next_action", code, rejection.FailingField, core.Malformed)
		}
	})
}
