//go:build !windows

package kernel

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func (k *Kernel) recoverDesktopEvolution(context.Context, pgx.Tx) error { return nil }
