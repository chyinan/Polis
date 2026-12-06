package kernel

import (
	"context"
	"errors"
	"testing"

	"polis/internal/core"
)

func TestTaskSubmitPreservesGuardDenial(t *testing.T) {
	k := &Kernel{incarnation: "incarnation"}
	binding := Binding{
		scope: Scope{company: "company"}, session: "session", employee: "employee",
		task: "task", epoch: 1, incarnation: k.incarnation,
	}
	tx := &resaveValidationTx{
		metadata: resaveValidationRow{
			"active", binding.employee, binding.task, binding.epoch, binding.incarnation,
			binding.epoch, "paused", true,
		},
	}
	_, err := k.checkSession(context.Background(), tx, binding, true)
	if !errors.Is(err, core.Denied) {
		t.Fatalf("write guard returned %v, want %s", err, core.Denied)
	}

	for _, phase := range []string{"staging", "publication"} {
		t.Run(phase, func(t *testing.T) {
			rejection, code := productDeliveryCodeRejection(wrapDeliveryError(phase, err))
			if code != core.Denied || rejection.ReasonCode != "task_state_disallows_delivery" ||
				rejection.FailingField != "task_state" || rejection.TransactionOutcome != "not_started" {
				t.Errorf("got code=%q reason=%q field=%q outcome=%q, want POLICY_DENIED/task_state_disallows_delivery/task_state/not_started",
					code, rejection.ReasonCode, rejection.FailingField, rejection.TransactionOutcome)
			}
		})
	}
}
