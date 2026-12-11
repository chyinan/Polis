// pattern: Functional Core
package kernel

// Maintenance engineers submit through repository_verify; every other product
// employee only has workspace_check and task_submit, so the retry hint must
// name the tools that employee can actually call.
const (
	maintenanceNoSubmitRetryNote = "上次会话在未调用 repository_verify 的情况下结束。本次不要等待同事回复；完成改动后必须调用 repository_verify 提交。"
	maintenanceProviderRetryNote = "上次会话因提供方运行错误中断（不是未提交）。请基于工作区现有进度继续，完成改动后调用 repository_verify 提交。"
)

// noSubmitRetryPolicy picks the auto-retry marker, hint and limit for a worker
// session that stopped without submitting. Markers and limits do not depend on
// the employee kind so existing flow_note counters stay compatible.
func noSubmitRetryPolicy(providerFailed, maintenanceEngineer bool) (marker, note string, limit int) {
	if providerFailed {
		marker, note, limit = providerRetryMarker, providerRetryNote, providerRetryLimit
		if maintenanceEngineer {
			note = maintenanceProviderRetryNote
		}
		return marker, note, limit
	}
	marker, note, limit = noSubmitRetryMarker, noSubmitRetryNote, noSubmitRetryLimit
	if maintenanceEngineer {
		note = maintenanceNoSubmitRetryNote
	}
	return marker, note, limit
}
