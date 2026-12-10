package codex

// MaintenanceEmployeeTools is assigned only to the employee named by a
// maintenance case. The runtime binds the repository and verifier on its side.
func MaintenanceEmployeeTools() []any {
	return MaintenanceTaskTools("", false)
}

func MaintenanceTaskTools(phase string, exploration bool) []any {
	supervisor := phase == "plan" || phase == "review"
	path := map[string]any{"type": "string", "maxLength": 1024}
	content := map[string]any{"type": "string", "maxLength": 65536}
	offset := map[string]any{"type": "integer", "minimum": 0}
	var tools []any
	for _, raw := range ProductEmployeeTools() {
		switch raw.(map[string]any)["name"] {
		case "polis_workspace_read", "polis_workspace_replace", "polis_workspace_check", "polis_task_submit":
			if !supervisor {
				continue
			}
		case "polis_mcp_call", "polis_mcp_describe", "polis_mcp_list":
			if supervisor {
				continue
			}
		}
		tools = append(tools, raw)
	}
	tools = append(tools, productTools([]peerToolDefinition{
		{"repository_list", "List one source directory. Use an empty path for the root. A supervisor sees the immutable base while planning or the verified candidate while reviewing.", map[string]any{"path": path}},
		{"repository_read", "Read a source file. Large files return a page of text with nextOffset for the next call.", map[string]any{"path": path, "offset": offset}},
		{"repository_search", "Search for literal, case-sensitive text in the assigned source. An empty path searches the repository. Narrow the path if the search returns 64 matches.", map[string]any{"path": path, "query": map[string]any{"type": "string", "minLength": 1, "maxLength": 256}}},
	})...)
	if exploration && phase != "review" {
		tools = append(tools, productTools([]peerToolDefinition{
			{"evolution_no_change", "Conclude an exploratory inspection with no proposed change. Summarize the inspected files, evidence and any follow-up for the next inspection.", map[string]any{"summary": map[string]any{"type": "string", "minLength": 1, "maxLength": 1024}}},
		})...)
	}
	if phase == "review" {
		tools = append(tools, productTools([]peerToolDefinition{
			{"repository_evidence", "Read the verified candidate diff or test report. Start at offset 0, then follow nextOffset until it is absent.", map[string]any{"section": map[string]any{"type": "string", "enum": []string{"diff", "tests"}}, "offset": offset}},
		})...)
	}
	if supervisor {
		return tools
	}
	return append(tools, productTools([]peerToolDefinition{
		{"repository_write", "Create or replace a text file in the assigned checkout. For small changes to existing files use repository_edit.", map[string]any{"path": path, "content": content}},
		{"repository_edit", "Replace one unique exact text occurrence in an existing file. Use enough surrounding context to identify the edit uniquely.", map[string]any{"path": path, "before": content, "after": content}},
		{"repository_remove", "Remove one file from the assigned maintenance checkout.", map[string]any{"path": path}},
		{"repository_exec", "Run one read-only diagnostic command in the assigned checkout. argv is an array, never a shell string. Allowed: git status|log|diff|show|ls-files and go vet|list. Shell metacharacters, absolute or parent paths, and flags that run programs or write files are refused without starting a process. Runs offline with a 30s limit, a 64 KiB output cap and no inherited credentials. It cannot run tests: tests run only through repository_verify.", map[string]any{"argv": map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": map[string]any{"type": "string", "maxLength": 1024}}}},
		{"repository_diff", "Review changes against the pinned base. Large patches return a page of text with nextOffset for the next call.", map[string]any{"offset": offset}},
		{"repository_verify", "Freeze the changed source and run the configured checks against the base and candidate. This submits a passing candidate and its patch for review.", nil},
	})...)
}
