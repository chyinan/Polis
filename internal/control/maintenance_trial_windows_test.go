package control

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutomaticTrialRequiresMatchingReceiptFromOperatorScript(t *testing.T) {
	ctx := context.Background()
	scripts, repository, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("POLIS_MAINTENANCE_OPERATOR_SCRIPTS", scripts)
	t.Setenv("POLIS_MAINTENANCE_REPOSITORY", repository)
	t.Setenv("POLIS_MAINTENANCE_STATE_ROOT", state)
	t.Setenv("POLIS_WORKBENCH_ADDR", "127.0.0.1:56122")
	t.Setenv("POLIS_DESKTOP_SESSION_TOKEN", "local-desktop-token")
	t.Setenv("POLIS_DSN", "live-database-secret")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(scripts, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("maintenance-backend.Dockerfile", "")
	write("maintenance-trial-proxy.conf", "")
	const command = `[CmdletBinding()]
param([string]$Repository,[uri]$WorkbenchUrl,[string]$BuilderImage,[switch]$SmokeOnly,[switch]$AutomaticTrial,[switch]$CheckTrialReady)
if ($env:POLIS_DSN -or !$SmokeOnly -or $WorkbenchUrl.Port -ne 56122) { exit 2 }
if ($CheckTrialReady) {
    if ($env:POLIS_DESKTOP_SESSION_TOKEN -or $AutomaticTrial) { exit 3 }
    Write-Output 'POLIS_TRIAL_READY'
    return
}
if (!$AutomaticTrial -or $env:POLIS_DESKTOP_SESSION_TOKEN -cne 'local-desktop-token') { exit 4 }
Write-Output "POLIS_TRIAL_PASSED $env:POLIS_MAINTENANCE_TRIAL_COMPANY $env:POLIS_MAINTENANCE_TRIAL_CASE $env:POLIS_MAINTENANCE_TRIAL_BASE_COMMIT $env:POLIS_MAINTENANCE_TRIAL_CANDIDATE_COMMIT"
`
	write("try-maintenance-version.ps1", command)
	if err := checkMaintenanceTrial(ctx); err != nil {
		t.Fatal(err)
	}
	trial := func() error {
		return runMaintenanceTrial(ctx, "-ActivateForMaintenance", "case10", strings.Repeat("a", 40), strings.Repeat("c", 40))
	}
	if err := trial(); err != nil {
		t.Fatal(err)
	}
	write("try-maintenance-version.ps1", strings.ReplaceAll(command, "$env:POLIS_MAINTENANCE_TRIAL_CASE", "other-case"))
	if err := trial(); err == nil {
		t.Fatal("accepted receipt belonging to another case")
	}
	write("try-maintenance-version.ps1", command+"\n[Console]::Error.WriteLine('POLIS_TRIAL_ERROR health')\n[Console]::Error.WriteLine('local-desktop-token')\nexit 1")
	if err := trial(); err == nil || strings.Contains(err.Error(), "local-desktop-token") || !strings.Contains(err.Error(), "启动") {
		t.Fatalf("expected static health failure, got %v", err)
	}
	t.Setenv("POLIS_WORKBENCH_ADDR", "192.0.2.1:56122")
	if _, err := trialCommand(ctx); err == nil {
		t.Fatal("accepted a remote workbench endpoint")
	}
	t.Setenv("POLIS_WORKBENCH_ADDR", "127.0.0.1:56122")
	t.Setenv("POLIS_MAINTENANCE_STATE_ROOT", scripts)
	if _, err := trialCommand(ctx); err == nil {
		t.Fatal("accepted employee-controlled scripts")
	}
}
