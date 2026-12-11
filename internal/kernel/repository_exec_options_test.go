package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"polis/internal/core"
)

func TestRepositoryExecSchemaOffersDirAndTimeout(t *testing.T) {
	tool, ok := maintenanceToolNames("")["polis_repository_exec"]
	if !ok {
		t.Fatal("the engineer tool surface does not offer repository_exec")
	}
	// Round-trip through JSON so the check does not depend on Go container types.
	raw, err := json.Marshal(tool["inputSchema"])
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required             []string                  `json:"required"`
		AdditionalProperties *bool                     `json:"additionalProperties"`
		Properties           map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "command" {
		t.Fatalf("required = %v, want only command", schema.Required)
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatal("additionalProperties must be false")
	}
	dir := schema.Properties["dir"]
	if dir == nil || dir["type"] != "string" || fmt.Sprint(dir["maxLength"]) != "256" {
		t.Fatalf("dir schema = %v", dir)
	}
	timeout := schema.Properties["timeoutSeconds"]
	if timeout == nil || timeout["type"] != "integer" || fmt.Sprint(timeout["minimum"]) != "10" || fmt.Sprint(timeout["maximum"]) != "600" {
		t.Fatalf("timeoutSeconds schema = %v", timeout)
	}
	if schema.Properties["command"] == nil {
		t.Fatal("command property disappeared")
	}
	for _, phase := range []string{"plan", "review"} {
		if _, offered := maintenanceToolNames(phase)["polis_repository_exec"]; offered {
			t.Fatalf("%s phase must not be offered repository_exec", phase)
		}
	}
}

func TestRepositoryExecRejectsEscapingDir(t *testing.T) {
	engineer := EmployeeTools{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{}}
	for _, payload := range []string{
		`{"command":["go","vet","./..."],"dir":"../.."}`,
		`{"command":["go","vet","./..."],"dir":"/etc"}`,
		`{"command":["go","vet","./..."],"timeoutSeconds":9999}`,
		`{"command":["go","vet","./..."],"timeoutSeconds":5}`,
		`{"command":["go","vet","./..."],"unknown":1}`,
	} {
		if _, err := engineer.call(context.Background(), "repository_exec", "exec", []byte(payload)); err != core.Malformed {
			t.Errorf("engineer %s: %v, want Malformed", payload, err)
		}
	}
	// Supervisors stay denied even when the request is well formed.
	for _, phase := range []string{"plan", "review"} {
		supervisor := EmployeeTools{ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{SupervisorPhase: phase}}
		if _, err := supervisor.call(context.Background(), "repository_exec", "exec", []byte(`{"command":["go","vet","./..."],"dir":"internal/kernel","timeoutSeconds":300}`)); err != core.Denied {
			t.Errorf("%s supervisor: %v, want Denied", phase, err)
		}
	}
}
