// pattern: Functional Core
package workbench

import (
	"fmt"
	"strings"
	"time"
)

// maxSummaryItems bounds every category of the periodic summary.
const maxSummaryItems = 5

// summaryWindow is the look-back window described by the periodic summary.
const summaryWindow = 24 * time.Hour

// SummaryItem is one human-readable line of the periodic summary.
type SummaryItem struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// PeriodicSummary is a human-readable digest of what the company has done.
type PeriodicSummary struct {
	Headline      string        `json:"headline"`
	WindowStart   string        `json:"windowStart"`
	WindowEnd     string        `json:"windowEnd"`
	Completed     []SummaryItem `json:"completed"`
	InProgress    []SummaryItem `json:"inProgress"`
	Collaboration []SummaryItem `json:"collaboration"`
	Attention     []SummaryItem `json:"attention"`
}

// BuildPeriodicSummaryNow summarizes the overview at the current time.
func BuildPeriodicSummaryNow(overview CompanyOverviewView) PeriodicSummary {
	return BuildPeriodicSummary(overview, time.Now().UTC())
}

// BuildPeriodicSummary groups an overview into completed work, work in
// progress, collaboration obligations and items that need attention. Every
// category is a non-nil slice with at most maxSummaryItems entries; the
// headline counts the full, untruncated categories.
func BuildPeriodicSummary(overview CompanyOverviewView, now time.Time) PeriodicSummary {
	now = now.UTC()
	var completed, inProgress, collaboration, attention []SummaryItem

	for _, artifact := range overview.Artifacts {
		switch {
		case isFailedArtifact(artifact):
			attention = append(attention, SummaryItem{Title: "产物未通过：" + artifact.ArtifactID, Detail: fmt.Sprintf("任务 %s 的产物状态为 %s，评审结论为 %s。", artifact.TaskID, artifact.State, artifact.Verdict)})
		case strings.EqualFold(artifact.Verdict, "passed"):
			completed = append(completed, SummaryItem{Title: "产物已通过：" + artifact.ArtifactID, Detail: fmt.Sprintf("员工 %s 为任务 %s 提交的产物已通过验证。", artifact.AuthorEmployeeID, artifact.TaskID)})
		}
	}
	for _, milestone := range overview.Mission.Milestones {
		if isVerifiedState(milestone.State) {
			completed = append(completed, SummaryItem{Title: "里程碑已验证：" + milestone.Label, Detail: "该里程碑已经通过验证。"})
		}
	}
	for _, task := range overview.Tasks {
		switch {
		case strings.EqualFold(task.State, "working"):
			inProgress = append(inProgress, SummaryItem{Title: "进行中：" + firstNonEmptyText(task.Title, task.TaskID), Detail: fmt.Sprintf("由员工 %s 负责，当前验收状态：%s。", task.OwnerEmployeeID, firstNonEmptyText(task.Acceptance, "未知"))})
		case isVerifiedState(task.State):
			completed = append(completed, SummaryItem{Title: "任务已完成：" + firstNonEmptyText(task.Title, task.TaskID), Detail: fmt.Sprintf("由员工 %s 完成。", task.OwnerEmployeeID)})
		}
	}
	for _, obligation := range overview.Obligations {
		collaboration = append(collaboration, SummaryItem{Title: "协作义务：" + obligation.ObligationID, Detail: fmt.Sprintf("负责人 %s，状态 %s。%s", obligation.OwnerEmployeeID, obligation.State, obligation.Note)})
	}
	for _, item := range overview.Attention {
		attention = append(attention, SummaryItem{Title: item.Title, Detail: item.Description})
	}

	summary := PeriodicSummary{
		Headline:      fmt.Sprintf("近 24 小时：已完成 %d 项，进行中 %d 项，协作事项 %d 项，需要关注 %d 项。", len(completed), len(inProgress), len(collaboration), len(attention)),
		WindowStart:   now.Add(-summaryWindow).Format(time.RFC3339),
		WindowEnd:     now.Format(time.RFC3339),
		Completed:     capSummaryItems(completed),
		InProgress:    capSummaryItems(inProgress),
		Collaboration: capSummaryItems(collaboration),
		Attention:     capSummaryItems(attention),
	}
	return summary
}

func capSummaryItems(items []SummaryItem) []SummaryItem {
	if len(items) > maxSummaryItems {
		items = items[:maxSummaryItems]
	}
	if items == nil {
		return []SummaryItem{}
	}
	return items
}

func isFailedArtifact(artifact ArtifactSummary) bool {
	switch strings.ToLower(artifact.Verdict) {
	case "failed", "rejected":
		return true
	}
	return strings.EqualFold(artifact.State, "failed")
}

func isVerifiedState(state string) bool {
	switch strings.ToLower(state) {
	case "verified", "passed", "completed", "done", "accepted":
		return true
	}
	return false
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
