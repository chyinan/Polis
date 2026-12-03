package control

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"polis/internal/kernel"
	"polis/internal/organization"
	"polis/internal/provider"
)

func TestEmployeeModelReadinessUsesParticipatingAndPinnedRoster(t *testing.T) {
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
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Only probe file readiness; neither CLI is launched by this test.
	t.Setenv("POLIS_OPENCODE_BINARY", executable)
	cfg := provider.CodexRuntimeConfig{Model: "offline-codex", Effort: "high", ToolCallLimit: 16}
	adapter, err := NewLocalWorkerAdapter(k, provider.NewCodexRuntime(cfg), cfg)
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("models-%x", time.Now().UnixNano())
	draft := organization.CompanyDraft{ID: id, Name: id, WorkspaceRoot: t.TempDir(), Roster: []organization.EmployeeDraft{
		{ID: "emp-backend", DisplayName: "Developer", Role: "engineering", ModelProfile: "opencode:local/employee#default"},
		{ID: "second", DisplayName: "Editor", Role: "editing", ModelProfile: "opencode:local/editor#default"},
	}}
	if _, err = k.TXCreateCompanyWithOrganization(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if err = adapter.rosterReadiness(ctx, id, true, ""); err != nil {
		t.Fatalf("OpenCode team with unavailable company Codex: %v", err)
	}
	draft.Roster[1].ModelProfile = "company-default"
	if _, err = k.TXUpdateCompanyWithOrganization(ctx, draft, "choose-default"); err != nil {
		t.Fatal(err)
	}
	if err = adapter.rosterReadiness(ctx, id, true, ""); err == nil {
		t.Fatal("unavailable participating Codex employee appeared ready")
	}
	if err = adapter.rosterReadiness(ctx, id, false, "emp-backend"); err != nil {
		t.Fatalf("pinned available employee: %v", err)
	}
	if err = adapter.rosterReadiness(ctx, id, false, "second"); err == nil {
		t.Fatal("unavailable pinned employee appeared ready")
	}
}
