// pattern: Functional Core
// Recipient resolution for peer_send, including mission-wide broadcast.
package kernel

import (
	"sort"

	"polis/internal/core"
)

// peerBroadcastRecipient addresses every other active teammate in the mission.
const peerBroadcastRecipient = "*"

// peerCandidate is one possible destination task owned by a teammate.
type peerCandidate struct{ task, owner, state, mission string }

func peerStateActive(state string) bool { return state == "ready" || state == "working" }

// resolvePeerRecipients selects the destination tasks for a peer_send.
// candidates must already be ordered by delivery preference (best first) and
// are restricted by the caller to the sender's mission and enabled employees.
//   - recipient "": exactly one candidate is required (Malformed if several).
//   - recipient "*": one task per teammate, every active teammate, ordered by owner.
//   - otherwise: the best task owned by the named teammate.
//
// The sender is never a recipient. A requirement change only reaches active tasks.
func resolvePeerRecipients(candidates []peerCandidate, sender, recipient string, changesRequirements bool) ([]peerCandidate, error) {
	broadcast := recipient == peerBroadcastRecipient
	var eligible []peerCandidate
	for _, c := range candidates {
		if c.owner == sender {
			continue
		}
		if (changesRequirements || broadcast) && !peerStateActive(c.state) {
			continue
		}
		eligible = append(eligible, c)
	}
	switch {
	case recipient == "":
		if len(eligible) == 0 {
			return nil, core.OutOfScope
		}
		if len(eligible) > 1 {
			return nil, core.Malformed
		}
		return eligible, nil
	case broadcast:
		seen := map[string]bool{}
		var out []peerCandidate
		for _, c := range eligible {
			if seen[c.owner] {
				continue
			}
			seen[c.owner] = true
			out = append(out, c)
		}
		if len(out) == 0 {
			return nil, core.OutOfScope
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].owner < out[j].owner })
		return out, nil
	default:
		for _, c := range eligible {
			if c.owner == recipient {
				return []peerCandidate{c}, nil
			}
		}
		return nil, core.OutOfScope
	}
}
