// pattern: Functional Core
// Dynamic task goal: folds an acknowledged requirement change into the task's
// flow_note so work_current, review and recovery all see the current goal.
package kernel

import (
	"strings"

	"polis/internal/core"
)

const (
	// requirementChangeMarker starts every appended change segment.
	requirementChangeMarker = "\n需求变更（来自 "
	// requirementChangeBodyLimit bounds one change body (bytes).
	requirementChangeBodyLimit = 1024
	// requirementChangeSenderLimit bounds the sender label (bytes).
	requirementChangeSenderLimit = 64
)

// requirementChangeNote appends a requirement change to note. The original
// goal at the start of note is always kept; when the result would exceed
// core.MaxContent the oldest change segments are dropped first. A blank
// sender or body leaves note unchanged. The result is valid UTF-8 whenever
// note is.
func requirementChangeNote(note, sender, body string) string {
	sender = clipDelegationText(strings.TrimSpace(sender), requirementChangeSenderLimit)
	body = clipDelegationText(strings.TrimSpace(body), requirementChangeBodyLimit)
	if sender == "" || body == "" {
		return note
	}
	head, tail := note, ""
	if i := strings.Index(note, requirementChangeMarker); i >= 0 {
		head, tail = note[:i], note[i:]
	}
	var segments []string
	for _, part := range strings.Split(tail, requirementChangeMarker) {
		if part != "" {
			segments = append(segments, requirementChangeMarker+part)
		}
	}
	segments = append(segments, requirementChangeMarker+sender+"）："+body)
	total := func() int {
		n := len(head)
		for _, s := range segments {
			n += len(s)
		}
		return n
	}
	for len(segments) > 1 && total() > core.MaxContent {
		segments = segments[1:]
	}
	if total() > core.MaxContent {
		room := core.MaxContent - len(head)
		if room <= 0 {
			return clipDelegationText(head, core.MaxContent)
		}
		segments[0] = clipDelegationText(segments[0], room)
	}
	return head + strings.Join(segments, "")
}
