package kernel

import (
	"strings"
	"testing"
)

func TestEvolutionHistoryDigestCountsStatuses(t *testing.T) {
	got := evolutionHistoryDigest([]evolutionRecord{
		{Status: "promoted"},
		{Status: "failed", Reason: "worker_blocked"},
		{Status: "failed", Reason: "ineligible_change"},
		{Status: "no_change"},
	})
	for _, want := range []string{"共 4 轮", "promoted×1", "failed×2", "no_change×1", "worker_blocked×1", "ineligible_change×1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("digest missing %q: %s", want, got)
		}
	}
}

func TestEvolutionHistoryDigestWarnsConsecutiveSameReason(t *testing.T) {
	got := evolutionHistoryDigest([]evolutionRecord{
		{Status: "failed", Reason: "worker_blocked"},
		{Status: "failed", Reason: "worker_blocked"},
		{Status: "failed", Reason: "worker_blocked"},
		{Status: "promoted"},
	})
	if !strings.Contains(got, "连续 3 轮") || !strings.Contains(got, "worker_blocked") || !strings.Contains(got, "警告") {
		t.Fatalf("missing consecutive failure warning: %s", got)
	}
}

func TestEvolutionHistoryDigestNoWarningWhenInterrupted(t *testing.T) {
	got := evolutionHistoryDigest([]evolutionRecord{
		{Status: "failed", Reason: "worker_blocked"},
		{Status: "promoted"},
		{Status: "failed", Reason: "worker_blocked"},
		{Status: "failed", Reason: "worker_blocked"},
	})
	if strings.Contains(got, "警告") || strings.Contains(got, "连续") {
		t.Fatalf("unexpected warning for interrupted run: %s", got)
	}
}

func TestEvolutionHistoryDigestRepeatedDirection(t *testing.T) {
	got := evolutionHistoryDigest([]evolutionRecord{
		{Status: "failed", Reason: "ineligible_change", Summary: "前端改动未能晋升"},
		{Status: "failed", Reason: "trial_health_failed", Summary: "前端构建失败"},
		{Status: "promoted", Summary: "桌面外壳"},
	})
	if !strings.Contains(got, "近期反复失败方向：前端") {
		t.Fatalf("missing repeated direction: %s", got)
	}
	if strings.Contains(got, "桌面") || strings.Contains(got, "警告") {
		t.Fatalf("unexpected extra findings: %s", got)
	}
}

func TestEvolutionHistoryDigestEmpty(t *testing.T) {
	if got := evolutionHistoryDigest(nil); got != "" {
		t.Fatalf("empty history must give empty digest, got %q", got)
	}
}

func TestEvolutionInspectionBriefIncludesDigest(t *testing.T) {
	with := evolutionInspectionBrief("某轮 · failed · worker_blocked", "共 1 轮：failed×1")
	stats := strings.Index(with, "\n近期结果统计\n共 1 轮：failed×1")
	records := strings.Index(with, "\n近期检查记录\n某轮")
	if stats < 0 || records < 0 || stats > records {
		t.Fatalf("digest must precede recent records: %s", with)
	}
	without := evolutionInspectionBrief("某轮 · failed · worker_blocked", "")
	if strings.Contains(without, "近期结果统计") {
		t.Fatalf("empty digest must add no section: %s", without)
	}
}
