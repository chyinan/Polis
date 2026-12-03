//go:build !windows

package control

import (
	"context"

	"polis/internal/core"
)

func checkMaintenanceTrial(context.Context) error {
	return core.ConflictError{CurrentState: "trial_setup_unavailable", Reason: "自动隔离试跑需要已配置的 Windows Polis 桌面版"}
}

func runMaintenanceTrial(ctx context.Context, _, _, _, _ string) error {
	return checkMaintenanceTrial(ctx)
}
