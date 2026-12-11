//go:build !windows

package kernel

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func (k *Kernel) recoverDesktopEvolution(context.Context, pgx.Tx) error { return nil }

// SweepAbandonedStops needs a trustworthy process-exit probe; only Windows has one here.
func (k *Kernel) SweepAbandonedStops(context.Context, func(string) bool) (int, error) { return 0, nil }
