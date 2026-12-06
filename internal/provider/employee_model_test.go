package provider

import "testing"

func TestEmployeeModelSelectionFollowsAdapterAndPreservesCompanyDefaults(t *testing.T) {
	config := CodexRuntimeConfig{Model: "company-codex", Effort: "high", ToolCallLimit: 19}
	codexRuntime := NewCodexRuntime(config)
	openCode := NewOpenCodeRuntime("gateway/company", "max", 19)
	for _, profile := range []string{"company-default", "deterministic/fake", "free-form legacy profile", "openai/gpt-6/high"} {
		got, err := EmployeeRuntime(codexRuntime, profile, &config)
		if err != nil || got != codexRuntime {
			t.Fatalf("legacy %q: runtime %T, err %v", profile, got, err)
		}
	}
	for _, test := range []struct {
		base     Runtime
		profile  string
		provider string
		model    string
		effort   string
	}{
		{codexRuntime, "codex:new-codex", "codex", "new-codex", "high"},
		{openCode, "opencode:gateway/namespace/engine:1#low", "opencode", "gateway/namespace/engine:1", "low"},
		{openCode, "opencode:gateway/engine", "opencode", "gateway/engine", "max"},
		{codexRuntime, "opencode:gateway/engine", "opencode", "gateway/engine", "default"},
		{openCode, "codex:new-codex#low", "codex", "new-codex", "low"},
		{openCode, "codex:new-codex", "codex", "new-codex", "medium"},
	} {
		got, err := EmployeeRuntime(test.base, test.profile, &config)
		if err != nil {
			t.Fatal(err)
		}
		p := got.ExecutionProfile()
		if EmployeeRuntimeTransport(got) != test.provider || p.Model != test.model || p.Effort != test.effort || p.Profile != test.model+"/"+test.effort || p.ToolCallLimit != 19 {
			t.Fatalf("%s produced %s/%s/%s", test.profile, EmployeeRuntimeTransport(got), p.Model, p.Effort)
		}
	}
	if codexRuntime.ExecutionProfile().Model != "company-codex" || openCode.ExecutionProfile().Model != "gateway/company" {
		t.Fatal("an employee selection changed the company default")
	}
	for _, p := range []string{"opencode:gateway/model", "codex:#max", "codex:model#", "codex:has spaces"} {
		if _, err := EmployeeRuntime(codexRuntime, p, nil); err == nil {
			t.Fatalf("fixed Codex runtime accepted %q", p)
		}
	}
	if _, err := EmployeeRuntime(openCode, "codex:new-codex", nil); err == nil {
		t.Fatal("fixed OpenCode runtime switched provider")
	}
}
