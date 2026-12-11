package kernel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"polis/internal/core"
	"polis/internal/runner"
)

func TestProductCommandArgvRefusesUnsafe(t *testing.T) {
	policyCases := map[string]string{
		`{"command":["rm","-rf","x"]}`:         runner.PolicyProgramNotAllowed,
		`{"command":["git","status","a;b"]}`:    runner.PolicyShellMetacharacter,
		`{"command":["git","diff","../x"]}`:     runner.PolicyPathEscape,
		`{"command":["git","push"]}`:            runner.PolicySubcommandNotAllowed,
		`{"command":["git","log","--git-dir=x"]}`: runner.PolicyForbiddenFlag,
	}
	for raw, want := range policyCases {
		_, err := productCommandArgv([]byte(raw))
		var refusal *runner.PolicyError
		if !errors.As(err, &refusal) || refusal.Code != want {
			t.Fatalf("%s: error = %v, want policy code %s", raw, err, want)
		}
	}
	tooMany := `{"command":["git"` + strings.Repeat(`,"log"`, 32) + `]}`
	for _, raw := range []string{`{"command":[]}`, `{}`, `{"command":["git","status"],"dir":"x"}`, `not json`, tooMany} {
		if _, err := productCommandArgv([]byte(raw)); !errors.Is(err, core.Malformed) {
			t.Fatalf("%.40s: error = %v, want core.Malformed", raw, err)
		}
	}
}

func TestProductCommandArgvAcceptsGitStatus(t *testing.T) {
	argv, err := productCommandArgv([]byte(`{"command":["git","status"]}`))
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(argv, " ")
	if argv[0] != "git" || !strings.Contains(joined, "--no-pager") || !strings.Contains(joined, "core.hooksPath=") || argv[len(argv)-1] != "status" {
		t.Fatalf("argv = %v", argv)
	}
}

func TestProductCommandDeniedForSupervisorAndMaintenance(t *testing.T) {
	for _, phase := range []string{"plan", "review"} {
		if productCommandAllowed(phase, false) {
			t.Fatalf("%s phase must not run commands", phase)
		}
	}
	if productCommandAllowed("work", true) {
		t.Fatal("a maintenance engineer must not run commands")
	}
	for _, phase := range []string{"work", "assigned", "revision", ""} {
		if !productCommandAllowed(phase, false) {
			t.Fatalf("%q phase must be allowed", phase)
		}
	}
	args := []byte(`{"command":["git","status"]}`)
	denied := []EmployeeTools{
		{},
		{ProductSurface: true, ReadOnly: true},
		{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{}},
		{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{SupervisorPhase: "plan"}},
		{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{SupervisorPhase: "review"}},
	}
	for i, employee := range denied {
		if _, err := employee.call(context.Background(), "command_run", "run", args); err != core.Denied {
			t.Fatalf("case %d command_run: %v", i, err)
		}
	}
}

// A refused command is answered before any workspace read or process start:
// the kernel is nil, so touching it would panic.
func TestProductCommandRefusedBeforeAnyProcess(t *testing.T) {
	employee := EmployeeTools{ProductSurface: true}
	result, err := employee.call(context.Background(), "command_run", "run", []byte(`{"command":["rm","-rf","x"]}`))
	if err != nil || result.Error != "COMMAND_REFUSED" || result.Detail != runner.PolicyProgramNotAllowed || result.Data != nil {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if _, err = employee.call(context.Background(), "command_run", "run", []byte(`{"command":[]}`)); !errors.Is(err, core.Malformed) {
		t.Fatalf("empty command: %v", err)
	}
}
