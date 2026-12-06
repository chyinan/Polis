package kernel

import (
	"encoding/json"
	"strings"
	"testing"

	"polis/internal/core"
)

func TestProductCheckpointHandoverArrayUnicodeLimit(t *testing.T) {
	for _, field := range []struct {
		name    string
		entries func(Checkpoint) []string
	}{
		{"facts", func(c Checkpoint) []string { return c.Facts }},
		{"decisions", func(c Checkpoint) []string { return c.Decisions }},
		{"rejected", func(c Checkpoint) []string { return c.Rejected }},
		{"failed_checks", func(c Checkpoint) []string { return c.FailedChecks }},
	} {
		t.Run(field.name, func(t *testing.T) {
			request := map[string]any{
				"kind":          "progress",
				"summary":       "Reviewed the checkpoint.",
				"facts":         []string{"Fact"},
				"decisions":     []string{"Decision"},
				"rejected":      []string{"Excluded"},
				"failed_checks": []string{"Check"},
				"next_action":   "Continue review.",
				"evidence_refs": []ProductCheckpointEvidenceRef{
					{ReceiptID: "receipt-1", Proves: "workspace_check_pass"},
				},
			}
			input := func(t *testing.T, value string) []byte {
				t.Helper()
				request[field.name].([]string)[0] = value
				raw, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}

			t.Run("accepts_512", func(t *testing.T) {
				value := strings.Repeat("交", 512)
				checkpoint, rejection, code := parseProductCheckpointRequest(input(t, value))
				if code != "" {
					t.Fatalf("512 characters rejected: code=%q reason=%q field=%q", code, rejection.ReasonCode, rejection.FailingField)
				}
				entries := field.entries(checkpoint)
				if len(entries) != 1 || entries[0] != value {
					t.Fatal("parsed entry differs from input")
				}
			})

			t.Run("rejects_513", func(t *testing.T) {
				_, rejection, code := parseProductCheckpointRequest(input(t, strings.Repeat("交", 513)))
				if code != core.Malformed || rejection.ReasonCode != "invalid_field_value" || rejection.FailingField != field.name+"[0]" {
					t.Fatalf("unexpected result for 513 characters: code=%q reason=%q field=%q", code, rejection.ReasonCode, rejection.FailingField)
				}
			})
		})
	}
}
