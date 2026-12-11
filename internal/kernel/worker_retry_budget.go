// pattern: Functional Core
package kernel

import "strings"

// retryAttempts counts how many times marker was already appended to flowNote.
// An empty marker never matches, so it counts as zero attempts.
func retryAttempts(flowNote, marker string) int {
	if marker == "" {
		return 0
	}
	return strings.Count(flowNote, marker)
}

// nextRetryState decides the task state after a worker session stopped without
// submitting. While the marker count is below limit the task goes back to
// 'ready' and the marker plus note are appended on a new line; otherwise the
// task is 'blocked' and flowNote is returned unchanged. It mirrors the SQL CASE
// it replaces, but can be unit-tested without a database.
func nextRetryState(flowNote, marker, note string, limit int) (state, newNote string) {
	if retryAttempts(flowNote, marker) < limit {
		return "ready", flowNote + "\n" + marker + " " + note
	}
	return "blocked", flowNote
}
