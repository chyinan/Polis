package kernel

import (
	"context"
	"encoding/json"
	"testing"

	"polis/internal/core"
	"polis/internal/taskvalidation"
)

func TestCurrentProductValidationReportsStaleFailedReceiptAfterResave(t *testing.T) {
	task := Task{ID: "task", Mission: "mission", Kind: core.TaskKindCompat}
	binding := Binding{scope: Scope{company: "company"}, session: "session"}
	const digest = "same-content"

	for _, tc := range []struct {
		name     string
		revision int64
		want     string
	}{
		{"older revision", 2, "validation_receipt_stale"},
		{"current revision", 3, "validation_not_passed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(taskvalidation.Result{
				TaskID: task.ID, MissionID: task.Mission, ConfigurationDigest: "binding",
				WorkspaceDigest: digest, WorkspaceRevision: tc.revision,
				SessionID: binding.session, Epoch: 1, Status: taskvalidation.StatusFail,
			})
			if err != nil {
				t.Fatal(err)
			}
			tx := &resaveValidationTx{
				metadata: resaveValidationRow{task.ID, "working", task.Mission, digest, int64(3), int64(1), "binding", "runner@1"},
				checks:   []resaveValidationRow{{"failed-check", false, raw}},
			}
			got, err := (&Kernel{}).currentProductValidation(context.Background(), tx, binding, task, digest)
			rejection, code := productDeliveryCodeRejection(err)
			if code != core.Denied || got.CheckID != "" || rejection.FailingField != "validation_receipt" {
				t.Fatalf("expected denial at validation_receipt without a CheckID, got qualification %+v, code %v, rejection %+v", got, code, rejection)
			}
			if rejection.ReasonCode != tc.want {
				t.Fatalf("reason code = %q, want %q", rejection.ReasonCode, tc.want)
			}
		})
	}
}
