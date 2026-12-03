package workbench_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Exercise the same operator script and environment used by the desktop IPC against the live test backend.
func checkDesktopVersionOwnership(t *testing.T, dsn, endpoint, token, ordinary, owner, caseID string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("Windows desktop version actions")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	// Preserve a historically valid approval in the ordinary company, including the same commits and case ID.
	if _, err = conn.Exec(ctx, "INSERT INTO missions(company_id,id,state,contract) VALUES($1,'legacy-version-action','succeeded','r0-arithmetic@1')", ordinary); err != nil {
		t.Fatal(err)
	}
	var base, candidate string
	err = conn.QueryRow(ctx, `INSERT INTO maintenance_cases(company_id,id,title,description,category,status,mission_id,employee_id,base_commit,candidate_commit,diff,test_evidence,passed)
SELECT $1,id,title,description,category,status,'legacy-version-action',employee_id,base_commit,candidate_commit,diff,test_evidence,passed
FROM maintenance_cases WHERE company_id=$2 AND id=$3 AND status='approved' RETURNING base_commit,candidate_commit`, ordinary, owner, caseID).Scan(&base, &candidate)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	stockDir := filepath.Join(root, "versions", base)
	if err = os.MkdirAll(stockDir, 0700); err != nil {
		t.Fatal(err)
	}
	stock := []byte("stock fixture")
	if err = os.WriteFile(filepath.Join(stockDir, "polis.exe"), stock, 0600); err != nil {
		t.Fatal(err)
	}
	write := func(name string, value map[string]string) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("stock-backend.json", map[string]string{"scopeRevision": "group-evolution-company@1", "baseCommit": base, "sha256": fmt.Sprintf("%x", sha256.Sum256(stock))})
	active := map[string]string{"companyId": owner, "caseId": caseID, "baseCommit": base, "candidateCommit": candidate}
	const pointer = "company-active-backend.json"
	write(pointer, active)
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "try-maintenance-version.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows resource_dir may return a verbatim path when launching from an installed desktop.
	script = "\\\\?\\" + script
	run := func(company, expected string, action ...string) {
		t.Helper()
		args := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-Repository", root, "-WorkbenchUrl", endpoint, "-SmokeOnly"}
		cmd := exec.CommandContext(ctx, "powershell", append(args, action...)...)
		cmd.Env = append(os.Environ(), "POLIS_DESKTOP_SESSION_TOKEN="+token, "POLIS_MAINTENANCE_TRIAL_COMPANY="+company, "POLIS_MAINTENANCE_TRIAL_CASE="+caseID)
		out, err := cmd.CombinedOutput()
		if expected == "" {
			if err != nil {
				t.Fatalf("authorized rollback: %v: %s", err, out)
			}
			return
		}
		if err == nil || !strings.Contains(string(out), expected) {
			t.Fatalf("expected %q: %v: %s", expected, err, out)
		}
		if _, err := os.Stat(filepath.Join(root, pointer)); err != nil {
			t.Fatal("denied action changed the selected version", err)
		}
	}
	for _, action := range [][]string{nil, {"-ActivateForMaintenance", root}, {"-RevertForMaintenance", root}} {
		run(ordinary, "current maintenance owner", action...)
	}
	active["caseId"] = "different-approved-case"
	write(pointer, active)
	run(owner, "different approved case", "-RevertForMaintenance", root)
	active["caseId"] = caseID
	write(pointer, active)
	run(owner, "", "-RevertForMaintenance", root)
	if _, err = os.Stat(filepath.Join(root, pointer)); !os.IsNotExist(err) {
		t.Fatalf("authorized revert retained selection: %v", err)
	}
}
