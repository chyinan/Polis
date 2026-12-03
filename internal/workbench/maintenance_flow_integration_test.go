package workbench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/control"
	"polis/internal/desktop"
	"polis/internal/kernel"
	"polis/internal/maintenance"
	"polis/internal/provider"
	"polis/internal/workbench"
)

// A real employee process connects to the private MCP bridge. Only the model's
// choices are scripted, keeping this integration test independent of credentials.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "acp" && os.Getenv("WORKBENCH_REPAIR_TEST_LOG") != "" {
		if err := runRepairEmployee(); err != nil {
			_ = os.WriteFile(os.Getenv("WORKBENCH_REPAIR_TEST_LOG"), []byte(err.Error()), 0600)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runRepairEmployee() error {
	input, output := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var request struct {
			ID     int
			Method string
			Params struct{ Prompt []struct{ Text string } }
		}
		if err := input.Decode(&request); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"mcpCapabilities": map[string]bool{"http": true}}}
		case "session/new":
			result = map[string]any{"sessionId": "test-employee", "configOptions": []map[string]string{{"id": "model", "currentValue": "test/employee"}, {"id": "mode", "currentValue": "polis"}}}
			if err := output.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "test-employee", "update": map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []map[string]string{{"name": "polis:assignment"}}}}}); err != nil {
				return err
			}
		case "session/prompt":
			if len(request.Params.Prompt) == 0 {
				return fmt.Errorf("expected an employee assignment")
			}
			prompt := request.Params.Prompt[0].Text
			var err error
			if strings.Contains(prompt, "Act as the assigned direct supervisor.") || strings.Contains(prompt, "Act as the independent specialist.") {
				err = exerciseSupervisorTools(prompt)
			} else {
				err = exerciseRepairTools(prompt)
			}
			if err != nil {
				return err
			}
			result = map[string]string{"stopReason": "end_turn"}
		default:
			return fmt.Errorf("unexpected ACP method %s", request.Method)
		}
		if err := output.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
			return err
		}
	}
}

func exerciseRepairTools(prompt string) error {
	var config struct {
		Model string
		MCP   struct {
			Servers struct{ Polis struct{ URL string } }
		}
	}
	raw, err := os.ReadFile("opencode.json")
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &config); err != nil {
		return err
	}
	if config.Model != "test/employee" {
		return fmt.Errorf("OpenCode launched with model %q; the roster selected test/employee", config.Model)
	}
	steps := []struct {
		name      string
		arguments map[string]string
	}{
		{"repository_read", map[string]string{"path": "internal/core/validation.go"}},
		{"repository_edit", map[string]string{"path": "internal/core/validation.go", "before": "return e.CurrentState", "after": "return e.Reason"}},
		{"repository_diff", map[string]string{}},
		{"repository_verify", map[string]string{}},
	}
	if strings.Contains(prompt, "Rename the arithmetic contract") {
		steps[1].arguments["before"] = "const Contract ="
		steps[1].arguments["after"] = "const ArithmeticContract ="
	} else if strings.Contains(prompt, "Add the requested repair note") {
		steps = steps[1:]
		steps[0].name = "repository_write"
		steps[0].arguments = map[string]string{"path": "internal/core/repair_note.go", "content": "// Regression repair verified.\npackage core\n"}
	}
	for index, step := range steps {
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": index + 1, "method": "tools/call", "params": map[string]any{"name": step.name, "arguments": step.arguments}})
		if err != nil {
			return err
		}
		req, err := http.NewRequest(http.MethodPost, config.MCP.Servers.Polis.URL, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("POLIS_OPENCODE_SESSION"))
		req.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		var result struct {
			Error  *struct{ Message string }
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		err = json.NewDecoder(response.Body).Decode(&result)
		response.Body.Close()
		if err != nil {
			return err
		}
		if response.StatusCode != http.StatusOK || result.Error != nil || result.Result.IsError || len(result.Result.Content) == 0 {
			return fmt.Errorf("%s failed, status=%d, rpc=%+v, content=%+v", step.name, response.StatusCode, result.Error, result.Result.Content)
		}
	}
	return nil
}

func TestMaintenanceRepairWorkbench(t *testing.T) {
	testMaintenanceWorkbench(t, false)
}

func testMaintenanceWorkbench(t *testing.T, unattended bool) {
	dsn := os.Getenv("POLIS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires a disposable PostgreSQL 18 database")
	}
	ctx := context.Background()
	k, err := kernel.Open(ctx, dsn, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	companyID := fmt.Sprintf("repair-ui-%x", time.Now().UnixNano())
	ordinaryID := "jocforge-" + companyID
	store, err := workbench.NewPostgresReadStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLIS_OPENCODE_BINARY", binary)
	employeeLog := filepath.Join(t.TempDir(), "employee-error.txt")
	t.Setenv("WORKBENCH_REPAIR_TEST_LOG", employeeLog)
	adapter, err := control.NewLocalWorkerAdapter(k, provider.NewOpenCodeRuntime("test/host", "default", 16), provider.CodexRuntimeConfig{ToolCallLimit: 16})
	if err != nil {
		t.Fatal(err)
	}
	service := control.NewService(k, adapter)
	defer service.Close()
	server := httptest.NewServer(desktop.Middleware("test-operator", workbench.NewHandler(store, service)))
	defer server.Close()
	path := server.URL + "/api/workbench/companies/" + companyID + "/maintenance"
	request := func(t *testing.T, method, url, token, body string, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Polis-Desktop-Token", token)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		content, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, req.URL.Path, resp.StatusCode, want, content)
		}
		return content
	}
	const token = "test-operator"
	parse := func(t *testing.T, data []byte) kernel.MaintenanceCase {
		t.Helper()
		var c kernel.MaintenanceCase
		if err := json.Unmarshal(data, &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Setenv("POLIS_MAINTENANCE_REPOSITORY", "")
	companies := server.URL + "/api/workbench/companies"
	newCompany := func(id, name string, dedicated bool) string {
		if dedicated && (unattended || os.Getenv("POLIS_TEST_MANAGER_FLOW") == "1") {
			return fmt.Sprintf(`{"id":%q,"name":%q,"workspaceRoot":".","roster":[{"id":"emp-backend","displayName":"Backend","role":"backend","managerId":"emp-planning","modelProfile":"opencode:test/employee#default"},{"id":"emp-frontend","displayName":"Frontend","role":"frontend","managerId":"emp-planning","modelProfile":"opencode:test/employee#default"},{"id":"emp-review","displayName":"Reviewer","role":"review","modelProfile":"opencode:test/employee#default"},{"id":"emp-planning","displayName":"Planner","role":"planning","standby":true,"modelProfile":"opencode:test/employee#default"}],"selfEvolution":true,"requestId":%q}`, id, name, "company-"+id)
		}
		return fmt.Sprintf(`{"id":%q,"name":%q,"workspaceRoot":".","roster":[{"id":"emp-backend","displayName":"Backend","role":"backend","modelProfile":"opencode:test/employee#default"}],"selfEvolution":%t,"requestId":%q}`, id, name, dedicated, "company-"+id)
	}
	request(t, "POST", companies, token, newCompany(ordinaryID, "JOCForge "+ordinaryID, false), 202)
	provision := newCompany(companyID, "Polis Evolution "+companyID, true)
	request(t, "POST", companies, token, provision, 202)
	t.Cleanup(func() {
		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(ctx)
		if _, err = conn.Exec(ctx, "UPDATE companies SET state='archived' WHERE id=$1", companyID); err != nil {
			t.Error(err)
		}
	})
	request(t, "POST", companies, token, provision, 202)
	request(t, "POST", companies, token, newCompany(companyID+"-other", "Second evolution company", true), 409)
	for _, id := range []string{ordinaryID, companyID} {
		request(t, "POST", companies+"/"+id+"/settings", token, `{"provider":"opencode","model":"test/host","effort":"default","profile":"test/host/default","requestId":"host-default"}`, 202)
	}
	var companyList []struct {
		ID            string
		SelfEvolution bool
		State         string
	}
	if err := json.Unmarshal(request(t, "GET", companies, token, "", 200), &companyList); err != nil {
		t.Fatal(err)
	}
	var ownerIDs []string
	for _, company := range companyList {
		if company.SelfEvolution && company.State == "active" {
			ownerIDs = append(ownerIDs, company.ID)
		}
	}
	if len(ownerIDs) != 1 || ownerIDs[0] != companyID {
		t.Fatalf("self-evolution owners: %v", ownerIDs)
	}
	request(t, "GET", path, "", "", 401)
	const intake = `{"title":"Restore mission rejection details","description":"ConflictError should retain the reason supplied by the controller.","requestId":"repair-request"}`
	ordinary := companies + "/" + ordinaryID
	request(t, "GET", ordinary+"/maintenance", token, "", 404)
	request(t, "POST", ordinary+"/maintenance", token, intake, 404)
	request(t, "POST", ordinary+"/maintenance/auto-dispatch", token, `{"enabled":true,"requestId":"request-auto"}`, 404)
	request(t, "POST", ordinary+"/maintenance/evolution", token, `{"enabled":true,"requestId":"request-evolution"}`, 404)
	first := parse(t, request(t, "POST", path, token, intake, 201))
	foreign := ordinary + "/maintenance/" + first.ID
	request(t, "GET", foreign, token, "", 404)
	request(t, "POST", foreign+"/start", token, `{"requestId":"start-foreign"}`, 404)
	for _, action := range []string{"approve", "reject"} {
		request(t, "POST", foreign+"/"+action, token, fmt.Sprintf(`{"requestId":"foreign-review","candidateCommit":%q}`, strings.Repeat("a", 40)), 404)
	}
	// Ordinary employees still receive a normal mission. Their private MCP
	// endpoint rejects the scripted employee's first repository call.
	var normalMission control.CommandReceipt
	missionBody := `{"title":"JOCForge task","goal":"Draft encoder notes","requestId":"ordinary-mission","acceptanceContract":{"revision":"text-acceptance@1","required_text":["notes"]}}`
	if err := json.Unmarshal(request(t, "POST", ordinary+"/missions", token, missionBody, 202), &normalMission); err != nil {
		t.Fatal(err)
	}
	missionPath := ordinary + "/missions/" + normalMission.TargetID
	request(t, "POST", missionPath+"/start", token, `{"collaborative":false,"requestId":"start-business"}`, 202)
	for until := time.Now().Add(20 * time.Second); ; {
		if log, err := os.ReadFile(employeeLog); err == nil {
			if !strings.Contains(string(log), "unknown Polis tool") {
				t.Fatalf("unexpected ordinary employee response: %s", log)
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("ordinary employee did not reach its private MCP endpoint")
		}
		time.Sleep(100 * time.Millisecond)
	}
	request(t, "POST", missionPath+"/cancel", token, `{"requestId":"close-business"}`, 202)
	if err := os.Remove(employeeLog); err != nil {
		t.Fatal(err)
	}
	if first.Status != "queued" || first.ID == "" {
		t.Fatalf("unexpected intake: %+v", first)
	}
	replay := parse(t, request(t, "POST", path, token, intake, 201))
	if replay.ID != first.ID {
		t.Fatal("duplicate request created another case")
	}
	var list control.MaintenanceOverview
	if err := json.Unmarshal(request(t, "GET", path, token, "", 200), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Cases) != 1 || list.Configured {
		t.Fatalf("unexpected maintenance overview: %+v", list)
	}
	detail := path + "/" + first.ID
	request(t, "POST", detail+"/start", token, `{"requestId":"unconfigured"}`, 409)
	if c := parse(t, request(t, "GET", detail, token, "", 200)); c.MissionID != "" {
		t.Fatal("unconfigured attempt bound a mission")
	}

	t.Run("employee checks version for review", func(t *testing.T) {
		image := os.Getenv("POLIS_TEST_MAINTENANCE_IMAGE")
		if image == "" {
			image = "polis-maintenance-go:local"
		}
		if err := exec.Command("docker", "image", "inspect", image).Run(); err != nil {
			t.Skipf("requires locally prepared Docker verification image %s", image)
		}
		repository := t.TempDir()
		git := func(args ...string) string {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = repository
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %s: %v", args, out, err)
			}
			return strings.TrimSpace(string(out))
		}
		git("init", "--quiet")
		checkout, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		trialSource := os.Getenv("POLIS_TEST_MAINTENANCE_SOURCE")
		if trialSource != "" {
			for _, dir := range []string{"cmd/polis", "internal", "db"} {
				if err := os.CopyFS(filepath.Join(repository, dir), os.DirFS(filepath.Join(trialSource, dir))); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"go.mod", "go.sum"} {
				contents, err := os.ReadFile(filepath.Join(trialSource, name))
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(repository, name), contents, 0600); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			if err := os.CopyFS(filepath.Join(repository, "internal", "core"), os.DirFS(filepath.Join(checkout, "internal", "core"))); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repository, "go.mod"), []byte("module polis\n\ngo 1.23\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		sourcePath := filepath.Join(repository, "internal", "core", "validation.go")
		original, err := os.ReadFile(sourcePath)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(original), "return e.Reason") != 1 {
			t.Fatal("conflict fixture no longer matches its source")
		}
		regressed := strings.Replace(string(original), "return e.Reason", "return e.CurrentState", 1)
		if err := os.WriteFile(sourcePath, []byte(regressed), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", ".")
		git("-c", "user.name=Polis Test", "-c", "user.email=polis@test.invalid", "-c", "commit.gpgSign=false", "commit", "-qm", "Reproduce lost mission rejection details")
		base := git("rev-parse", "HEAD")
		t.Setenv("POLIS_MAINTENANCE_REPOSITORY", repository)
		t.Setenv("POLIS_MAINTENANCE_BASE_COMMIT", "")
		t.Setenv("POLIS_MAINTENANCE_STATE_ROOT", t.TempDir())
		t.Setenv("POLIS_MAINTENANCE_IMAGE", image)
		t.Setenv("POLIS_MAINTENANCE_GO_PACKAGES", "./internal/core")
		if unattended {
			t.Setenv("POLIS_DESKTOP_SESSION_TOKEN", token)
			t.Setenv("POLIS_WORKBENCH_ADDR", strings.TrimPrefix(server.URL, "http://"))
			t.Setenv("POLIS_MAINTENANCE_OPERATOR_SCRIPTS", filepath.Join(checkout, "scripts"))
			call := func(method, suffix, body string, status int) []byte {
				return request(t, method, path+suffix, token, body, status)
			}
			checkUnattendedEvolution(t, service, first.ID, base, employeeLog, call)
			if git("rev-parse", "HEAD") != base || git("status", "--porcelain") != "" {
				t.Fatal("unattended promotion changed the operator's source checkout")
			}
			return
		}
		bound := parse(t, request(t, "POST", detail+"/start", token, `{"requestId":"run-repair"}`, 200))
		if bound.Evidence.BaseCommit != base || bound.MissionID == "" || bound.EmployeeID == "" {
			t.Fatalf("missing worker/repo binding: %+v", bound)
		}
		if os.Getenv("POLIS_TEST_MANAGER_FLOW") == "1" {
			dispatchCtx, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); service.RunMaintenanceDispatcher(dispatchCtx) }()
			defer func() { cancel(); <-done }()
			for deadline := time.Now().Add(150 * time.Second); time.Now().Before(deadline); {
				current := parse(t, request(t, "GET", detail, token, "", 200))
				if current.Status == "approved" && current.MissionState == "succeeded" && current.Evidence.Passed {
					return
				}
				if log, err := os.ReadFile(employeeLog); err == nil {
					t.Fatal(string(log))
				}
				time.Sleep(200 * time.Millisecond)
			}
			t.Fatal("manager did not finish review")
		}
		candidate := bound
		for deadline := time.Now().Add(4 * time.Minute); candidate.Status != "candidate"; {
			if log, err := os.ReadFile(employeeLog); err == nil {
				t.Fatalf("scripted employee failed: %s", log)
			}
			if candidate.Status == "verification_failed" || time.Now().After(deadline) {
				t.Fatalf("worker did not verify candidate: %+v", candidate)
			}
			time.Sleep(100 * time.Millisecond)
			candidate = parse(t, request(t, "GET", detail, token, "", 200))
		}
		evidence := candidate.Evidence
		if !evidence.Passed || evidence.BaseCommit != base || evidence.CandidateCommit == base || evidence.CandidateCommit == "" || !strings.Contains(evidence.Diff, "return e.Reason") || evidence.TestEvidence == "" {
			t.Fatalf("incomplete candidate evidence: %+v", evidence)
		}
		var comparison maintenance.VerificationResult
		if err := json.Unmarshal([]byte(evidence.TestEvidence), &comparison); err != nil {
			t.Fatal(err)
		}
		if comparison.Baseline.ExitCode == 0 || !strings.Contains(comparison.Baseline.Output, "TestConflictErrorKeepsMachineCodeAndHumanState") || comparison.Candidate.ExitCode != 0 || comparison.CandidateCommit != evidence.CandidateCommit {
			t.Fatalf("old and repaired behavior did not compare as expected: %+v", comparison)
		}
		if git("rev-parse", "HEAD") != base || git("status", "--porcelain") != "" {
			t.Fatal("repair modified the source checkout")
		}
		if git("rev-parse", evidence.CandidateCommit+"^") != base {
			t.Fatal("candidate does not descend from the tested base")
		}
		stale := fmt.Sprintf(`{"requestId":"stale-approval","candidateCommit":%q}`, base)
		request(t, "POST", detail+"/approve", token, stale, 409)
		approval := fmt.Sprintf(`{"requestId":"approve-repair","candidateCommit":%q}`, evidence.CandidateCommit)
		for i := 0; i < 2; i++ {
			approved := parse(t, request(t, "POST", detail+"/approve", token, approval, 200))
			if approved.Status != "approved" || approved.MissionState != "succeeded" {
				t.Fatalf("approval state: %+v", approved)
			}
		}
		if active, err := k.ActiveMissionID(ctx, companyID); err != nil || active != "" {
			t.Fatalf("approved case kept mission slot: active=%s error=%v", active, err)
		}
		t.Run("desktop version actions enforce company and case ownership", func(t *testing.T) {
			checkDesktopVersionOwnership(t, dsn, server.URL, token, ordinaryID, companyID, first.ID)
		})
		if trialSource != "" {
			script := filepath.Join(checkout, "scripts", "try-maintenance-version.ps1")
			trial := exec.CommandContext(ctx, "pwsh", "-NoProfile", "-File", script, "-Repository", repository, "-WorkbenchUrl", server.URL, "-CompanyId", companyID, "-CaseId", first.ID, "-BuilderImage", image, "-SmokeOnly")
			trial.Env = append(os.Environ(), "POLIS_DESKTOP_SESSION_TOKEN="+token)
			output, err := trial.CombinedOutput()
			marker := "Candidate " + evidence.CandidateCommit + " passed startup, migration, health and active-work checks."
			if err != nil || !strings.Contains(string(output), marker) {
				t.Fatalf("candidate runtime trial: %v\n%s", err, output)
			}
			t.Log(marker)
		}
		t.Run("company dispatches and reviews a second repair", func(t *testing.T) {
			second := parse(t, request(t, "POST", path, token, `{"requestId":"second-need","title":"Recover lost rejection details","description":"Repair ConflictError again from the same pinned base."}`, 201))
			request(t, "POST", path+"/auto-dispatch", token, `{"enabled":true,"requestId":"allow-auto"}`, 200)
			autoCtx, cancelAuto := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); service.RunMaintenanceDispatcher(autoCtx) }()
			defer func() { cancelAuto(); <-done }()
			secondPath := path + "/" + second.ID
			for deadline := time.Now().Add(4 * time.Minute); second.Status != "candidate" || second.AutoAttemptStatus != "started"; {
				if second.AutoAttemptStatus == "failed" || second.Status == "verification_failed" || time.Now().After(deadline) {
					t.Fatalf("automatic repair failed: %+v", second)
				}
				if log, err := os.ReadFile(employeeLog); err == nil {
					t.Fatalf("scripted employee: %s", log)
				}
				time.Sleep(100 * time.Millisecond)
				second = parse(t, request(t, "GET", secondPath, token, "", 200))
			}
			if !second.Evidence.Passed || second.Evidence.BaseCommit != base || second.Evidence.CandidateCommit == base {
				t.Fatalf("automatic candidate: %+v", second)
			}
			request(t, "POST", secondPath+"/reject", token, fmt.Sprintf(`{"requestId":"reject-stale","candidateCommit":%q}`, base), 409)
			reject := fmt.Sprintf(`{"requestId":"review-rejected","candidateCommit":%q}`, second.Evidence.CandidateCommit)
			for range 2 {
				rejected := parse(t, request(t, "POST", secondPath+"/reject", token, reject, 200))
				if rejected.Status != "rejected" || rejected.MissionState != "cancelled" {
					t.Fatalf("reject failed: %+v", rejected)
				}
			}
			if active, err := k.ActiveMissionID(ctx, companyID); err != nil || active != "" {
				t.Fatalf("rejected case holds slot: %s %v", active, err)
			}
			request(t, "POST", path+"/auto-dispatch", token, `{"enabled":false,"requestId":"disable-auto"}`, 200)
		})
	})
}
