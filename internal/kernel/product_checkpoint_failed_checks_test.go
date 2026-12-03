package kernel

import (
	"testing"

	"polis/internal/core"
)

func TestProductCheckpointRejectsNullFailedChecks(t *testing.T) {
	const request = `{
		"kind": "progress",
		"summary": "Reviewed the checkpoint contract.",
		"facts": ["The workspace check passed."],
		"decisions": ["Continue the review."],
		"rejected": [],
		"evidence_refs": [{"receipt_id": "receipt-1", "proves": "workspace_check_pass"}],
		"next_action": "Review the remaining checks."`

	for _, test := range []struct {
		name   string
		suffix string
	}{
		{"omitted", ""},
		{"empty_array", `, "failed_checks": []`},
		{"one_string", `, "failed_checks": ["build failed"]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, rejection, code := parseProductCheckpointRequest([]byte(request + test.suffix + "}"))
			if code != "" {
				t.Fatalf("valid failed_checks rejected: code=%q rejection=%+v", code, rejection)
			}
		})
	}

	t.Run("null", func(t *testing.T) {
		_, rejection, code := parseProductCheckpointRequest([]byte(request + `, "failed_checks": null}`))
		if code == "" {
			t.Fatal("parser accepted failed_checks: null")
		}
		if code != core.Malformed || rejection.ReasonCode != "invalid_field_type" ||
			rejection.FailingField != "failed_checks" || rejection.ActualCategory != "null" {
			t.Fatalf("expected a malformed failed_checks null rejection: code=%q rejection=%+v", code, rejection)
		}
	})
}
