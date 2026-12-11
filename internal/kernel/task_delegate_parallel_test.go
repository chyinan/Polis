package kernel

import (
	"errors"
	"os"
	"strings"
	"testing"

	"polis/internal/codex"
	"polis/internal/core"
)

func parallelCandidates() []delegateCandidate {
	return []delegateCandidate{
		{ID: "emp-backend", Enabled: true},
		{ID: "emp-frontend", Enabled: true},
		{ID: "emp-qa", Enabled: true},
		{ID: "emp-docs", Enabled: true},
		{ID: "emp-ops", Enabled: true},
		{ID: "emp-idle", Enabled: true, Standby: true},
	}
}

func TestResolveDelegationAllowsParallelDistinctRecipients(t *testing.T) {
	candidates := parallelCandidates()
	target, err := resolveParallelDelegation(candidates, "emp-backend", "emp-qa", "Test it", 1, []string{"emp-frontend"})
	if err != nil || target.ID != "emp-qa" {
		t.Fatalf("second parallel delegation = %q, %v", target.ID, err)
	}
	target, err = resolveParallelDelegation(candidates, "emp-backend", "emp-ops", "Deploy it", delegateChildLimit-1, []string{"emp-frontend", "emp-qa", "emp-docs"})
	if err != nil || target.ID != "emp-ops" {
		t.Fatalf("last parallel delegation = %q, %v", target.ID, err)
	}
	// The legacy entry point without owner knowledge still accepts the same cases.
	if target, err = resolveDelegation(candidates, "emp-backend", "emp-qa", "Test it", 3); err != nil || target.ID != "emp-qa" {
		t.Fatalf("resolveDelegation with 3 children = %q, %v", target.ID, err)
	}
}

func TestResolveDelegationRejectsDuplicateRecipient(t *testing.T) {
	candidates := parallelCandidates()
	_, err := resolveParallelDelegation(candidates, "emp-backend", "emp-frontend", "Again", 1, []string{"emp-frontend"})
	if !errors.Is(err, core.Conflict) {
		t.Fatalf("duplicate recipient error = %v, want Conflict", err)
	}
	// Malformed and unreachable requests keep their precedence over the duplicate rule.
	if _, err = resolveParallelDelegation(candidates, "emp-backend", "emp-backend", "Self", 1, []string{"emp-backend"}); !errors.Is(err, core.Malformed) {
		t.Fatalf("self delegation = %v, want Malformed", err)
	}
	if _, err = resolveParallelDelegation(candidates, "emp-backend", "*", "All", 1, []string{"*"}); !errors.Is(err, core.Malformed) {
		t.Fatalf("broadcast delegation = %v, want Malformed", err)
	}
	if _, err = resolveParallelDelegation(candidates, "emp-backend", "emp-idle", "Wake", 1, []string{"emp-idle"}); !errors.Is(err, core.OutOfScope) {
		t.Fatalf("standby delegation = %v, want OutOfScope", err)
	}
}

func TestResolveDelegationParallelLimit(t *testing.T) {
	if delegateChildLimit <= 1 {
		t.Fatalf("delegateChildLimit = %d, parallel delegation needs more than one", delegateChildLimit)
	}
	owners := []string{"emp-frontend", "emp-qa", "emp-docs", "emp-extra"}[:delegateChildLimit]
	_, err := resolveParallelDelegation(parallelCandidates(), "emp-backend", "emp-ops", "One too many", delegateChildLimit, owners)
	if !errors.Is(err, core.Conflict) {
		t.Fatalf("over the parallel limit = %v, want Conflict", err)
	}
}

func TestParallelDelegationMigrationIndexes(t *testing.T) {
	raw, err := os.ReadFile("../../db/migrations/00029_parallel_delegation.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	up, down, ok := strings.Cut(sql, "-- +goose Down")
	if !ok || !strings.Contains(up, "-- +goose Up") {
		t.Fatalf("migration lacks goose Up/Down sections:\n%s", sql)
	}
	if !strings.Contains(up, "DROP INDEX employee_handoff_once") {
		t.Fatal("up must drop the old single-child index")
	}
	delegation := "CREATE UNIQUE INDEX employee_delegation_once ON tasks(company_id,flow_parent,flow_generation,owner)"
	if !strings.Contains(up, delegation) || !strings.Contains(up, "flow_phase='assigned'") {
		t.Fatal("up must create a per-owner unique index for assigned children")
	}
	if !strings.Contains(up, "CREATE UNIQUE INDEX employee_handoff_once ON tasks(company_id,flow_parent,flow_generation,flow_phase)") || !strings.Contains(up, "flow_phase<>'assigned'") {
		t.Fatal("up must keep one row per generation for the non-assigned phases")
	}
	if !strings.Contains(down, "DROP INDEX employee_delegation_once") || !strings.Contains(down, "CREATE UNIQUE INDEX employee_handoff_once ON tasks(company_id,flow_parent,flow_generation,flow_phase) WHERE flow_parent IS NOT NULL;") {
		t.Fatal("down must restore the original index")
	}
}

func TestTaskDelegateToolDescribesParallelDelegation(t *testing.T) {
	var description string
	for _, raw := range codex.ProductEmployeeToolsWithDelegation() {
		tool := raw.(map[string]any)
		if tool["name"] == "polis_task_delegate" {
			description, _ = tool["description"].(string)
		}
	}
	if !strings.Contains(description, "parallel") || !strings.Contains(description, "4") || strings.Contains(description, "one delegation at a time") {
		t.Fatalf("task_delegate description does not explain parallel delegation: %q", description)
	}
}
