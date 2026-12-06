//go:build windows

// pattern: Imperative Shell
package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func discoverInstalledCodexForAccount(ctx context.Context) (string, string, error) {
	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(query, powershell, "-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding=[Text.Encoding]::UTF8; (Get-AppxPackage -Name OpenAI.Codex).InstallLocation")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.Output(); err == nil {
		root := strings.TrimSpace(string(out))
		binary := filepath.Join(root, "app", "resources", "codex.exe")
		helper := filepath.Join(filepath.Dir(binary), "codex-code-mode-host.exe")
		if filepath.IsAbs(root) {
			b, e := os.Stat(binary)
			h, he := os.Stat(helper)
			if e == nil && he == nil && b.Mode().IsRegular() && h.Mode().IsRegular() {
				return binary, helper, nil
			}
		}
	}
	return discoverInstalledCodex()
}

func readCodexBinaryVersion(ctx context.Context, binary string) (string, error) {
	command := exec.CommandContext(ctx, binary, "--version")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("Codex version query failed: %w", err)
	}
	version := strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0])
	if version == "" {
		return "", errors.New("Codex version query returned an empty version")
	}
	return version, nil
}
