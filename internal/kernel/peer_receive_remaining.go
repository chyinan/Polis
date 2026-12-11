// peer_receive reports how many unread messages remain after each read, so a
// receiver knows whether to read again immediately or stop waiting.
package kernel

import "context"

// peerReceiveData builds the peer_receive result payload. A nil message means
// the wait timed out with an empty inbox. Negative counts are treated as zero.
func peerReceiveData(msg *MissionPeerMessage, remaining int) any {
	if remaining < 0 {
		remaining = 0
	}
	if msg == nil {
		return map[string]any{"status": "empty", "remaining": 0}
	}
	return map[string]any{
		"id":                   msg.ID,
		"sender":               msg.Sender,
		"body":                 msg.Body,
		"changes_requirements": msg.ChangesRequirements,
		"remaining":            remaining,
	}
}

// remainingPeerMessages counts unread messages for this task. A failed count
// never blocks the read that already succeeded; it is reported as zero.
func (t EmployeeTools) remainingPeerMessages(ctx context.Context) int {
	k, b := t.Kernel, t.Binding
	var n int
	if err := k.pool.QueryRow(ctx, "SELECT count(*)"+unreadPeerMessages, b.scope.company, b.task, b.employee).Scan(&n); err != nil || n < 0 {
		return 0
	}
	return n
}
