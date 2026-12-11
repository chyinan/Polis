// pattern: Functional Core
package codex

// ProductRedirectTool is the task_redirect definition. Like task_delegate it
// is kept out of the pinned 17-tool base (ProductEmployeeTools) and out of the
// delegation surface; ProductEmployeeToolsWithRedirect adds it.
//
// goal is optional when cancel is true, so only task_id is schema-required.
func ProductRedirectTool() []any {
	return []any{map[string]any{
		"type":        "function",
		"name":        "polis_task_redirect",
		"description": "修改或撤回你自己委派出去的子任务（只能作用于你当前任务通过 task_delegate 委派、且尚未完成或取消的子任务，不能作用于其他任务）。task_id 是 task_delegate 返回的子任务 ID；goal 是新的目标（最多 1024 字节），会作为需求变更追加到子任务目标并通知该队友；设置 cancel=true 则撤回委派（此时可不填 goal）。",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string"},
				"goal":    map[string]any{"type": "string"},
				"cancel":  map[string]any{"type": "boolean"},
			},
			"required":             []string{"task_id"},
			"additionalProperties": false,
		},
	}}
}

// ProductEmployeeToolsWithRedirect is the delegation surface plus task_redirect.
func ProductEmployeeToolsWithRedirect() []any {
	return append(ProductEmployeeToolsWithDelegation(), ProductRedirectTool()...)
}
