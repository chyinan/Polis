// pattern: Functional Core
package codex

// ProductCommandTool is the command_run definition. Like task_delegate and
// task_redirect it is kept out of the pinned base (17), delegation (18) and
// redirect (19) surfaces; ProductEmployeeToolsWithCommand adds it.
//
// Only read-only diagnostics allowed by runner.DefaultCommandPolicy run.
func ProductCommandTool() []any {
	return []any{map[string]any{
		"type":        "function",
		"name":        "polis_command_run",
		"description": "Run one read-only diagnostic command (argv, no shell) in a throwaway directory that contains only your current task workspace as workspace.txt. Allowed: git status/log/diff/show/ls-files and go vet/list. Shell metacharacters, absolute or parent paths and unsafe flags are refused before any process starts. Output is capped at 64 KiB and the run is limited to 30 seconds.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": map[string]any{"type": "string", "maxLength": 1024}},
			},
			"required":             []string{"command"},
			"additionalProperties": false,
		},
	}}
}

// ProductEmployeeToolsWithCommand is the redirect surface plus command_run.
// It is opt-in: the default worker surface stays at 19 tools.
func ProductEmployeeToolsWithCommand() []any {
	return append(ProductEmployeeToolsWithRedirect(), ProductCommandTool()...)
}
