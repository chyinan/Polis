package kernel

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// evolutionRecord is the structured form of one recent self-evolution round.
// Records are ordered newest first.
type evolutionRecord struct {
	Title, Status, Reason, Summary string
}

// Directions that repeatedly failed are recognised by these fixed keywords.
var evolutionDirectionKeywords = []string{"前端", "桌面", "迁移"}

// evolutionHistoryDigest turns recent rounds into a short Chinese statistic
// so the next round can see repeated failures without re-reading every record.
func evolutionHistoryDigest(records []evolutionRecord) string {
	if len(records) == 0 {
		return ""
	}
	var promoted, failed, noChange, other int
	reasons := map[string]int{}
	for _, r := range records {
		switch r.Status {
		case "promoted":
			promoted++
		case "failed":
			failed++
			if reason := strings.TrimSpace(r.Reason); reason != "" {
				reasons[reason]++
			}
		case "no_change":
			noChange++
		default:
			other++
		}
	}
	lines := []string{fmt.Sprintf("共 %d 轮：promoted×%d，failed×%d，no_change×%d", len(records), promoted, failed, noChange)}
	if other > 0 {
		lines[0] += fmt.Sprintf("，其他×%d", other)
	}
	if len(reasons) > 0 {
		names := make([]string, 0, len(reasons))
		for name := range reasons {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			if reasons[names[i]] != reasons[names[j]] {
				return reasons[names[i]] > reasons[names[j]]
			}
			return names[i] < names[j]
		})
		parts := make([]string, 0, len(names))
		for _, name := range names {
			parts = append(parts, fmt.Sprintf("%s×%d", name, reasons[name]))
		}
		lines = append(lines, "失败原因："+strings.Join(parts, "，"))
	}
	// Newest-first run of failures that share one reason.
	if first := records[0]; first.Status == "failed" && strings.TrimSpace(first.Reason) != "" {
		run := 0
		for _, r := range records {
			if r.Status != "failed" || r.Reason != first.Reason {
				break
			}
			run++
		}
		if run >= 2 {
			lines = append(lines, fmt.Sprintf("警告：最近连续 %d 轮因 %s 失败，本轮换方向或先解决该原因", run, first.Reason))
		}
	}
	// Keywords shared by at least two of the latest failed rounds.
	var recentFailed []evolutionRecord
	for _, r := range records {
		if r.Status == "failed" {
			recentFailed = append(recentFailed, r)
			if len(recentFailed) == 5 {
				break
			}
		}
	}
	var repeated []string
	for _, keyword := range evolutionDirectionKeywords {
		hits := 0
		for _, r := range recentFailed {
			if strings.Contains(r.Summary, keyword) {
				hits++
			}
		}
		if hits >= 2 {
			repeated = append(repeated, keyword)
		}
	}
	if len(repeated) > 0 {
		lines = append(lines, "近期反复失败方向："+strings.Join(repeated, "、"))
	}
	return strings.Join(lines, "\n")
}

var evolutionReasonCode = regexp.MustCompile(`^[a-z_]+$`)

// evolutionRecordReason returns the real failure reason of a round. A round
// that failed while its stored reason was still a process state (started,
// claimed, queued) or empty carries the true reason, such as worker_blocked,
// only as a bare code in its summary. Any other reason is kept unchanged.
func evolutionRecordReason(reason, summary string) string {
	trimmed := strings.TrimSpace(reason)
	switch trimmed {
	case "", "started", "claimed", "queued":
		if code := strings.TrimSpace(summary); evolutionReasonCode.MatchString(code) {
			return code
		}
	}
	return reason
}
