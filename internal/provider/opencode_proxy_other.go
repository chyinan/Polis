//go:build !windows

package provider

import (
	"context"
	"os/exec"
)

func openCodeSystemProxy() []string { return nil }

func openCodeCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	return cmd
}
