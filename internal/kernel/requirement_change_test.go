package kernel

import (
	"strings"
	"testing"
	"unicode/utf8"

	"polis/internal/core"
)

func TestRequirementChangeNoteAppendsChange(t *testing.T) {
	got := requirementChangeNote("original goal", "emp-planning", "use the new API")
	if !strings.HasPrefix(got, "original goal") {
		t.Fatalf("original goal must stay at the start: %q", got)
	}
	if !strings.Contains(got, "emp-planning") || !strings.Contains(got, "use the new API") {
		t.Fatalf("sender and body missing: %q", got)
	}
	want := "original goal\n需求变更（来自 emp-planning）：use the new API"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRequirementChangeNoteIgnoresBlank(t *testing.T) {
	for _, c := range [][2]string{{"", "body"}, {"  ", "body"}, {"emp", ""}, {"emp", " \n\t"}} {
		if got := requirementChangeNote("goal", c[0], c[1]); got != "goal" {
			t.Fatalf("sender=%q body=%q changed note: %q", c[0], c[1], got)
		}
	}
}

func TestRequirementChangeNoteBoundsLength(t *testing.T) {
	goal := "目标：保持开头不变。" + strings.Repeat("g", 100)
	note := goal
	for i := 0; i < 20; i++ {
		note = requirementChangeNote(note, "emp-planning", string(rune('a'+i))+strings.Repeat("变", 600))
		if len(note) > core.MaxContent {
			t.Fatalf("round %d: length %d exceeds %d", i, len(note), core.MaxContent)
		}
		if !strings.HasPrefix(note, goal) {
			t.Fatalf("round %d: original goal lost", i)
		}
		if !utf8.ValidString(note) {
			t.Fatalf("round %d: invalid UTF-8", i)
		}
	}
	if !strings.Contains(note, "）：t变") {
		t.Fatalf("newest change must be kept")
	}
	// A goal that nearly fills the limit still stays bounded and valid.
	big := strings.Repeat("x", core.MaxContent-10)
	out := requirementChangeNote(big, "emp", strings.Repeat("变", 100))
	if len(out) > core.MaxContent || !strings.HasPrefix(out, big) || !utf8.ValidString(out) {
		t.Fatalf("large goal not handled: len=%d", len(out))
	}
}

func TestRequirementChangeNoteKeepsChineseIntact(t *testing.T) {
	body := strings.Repeat("中文需求", 400)
	got := requirementChangeNote("原始目标", "规划员", body)
	if !utf8.ValidString(got) || strings.ContainsRune(got, utf8.RuneError) {
		t.Fatalf("invalid UTF-8: %q", got)
	}
	if !strings.HasPrefix(got, "原始目标\n需求变更（来自 规划员）：中文需求") {
		t.Fatalf("unexpected prefix: %q", got)
	}
	if len(got) > core.MaxContent {
		t.Fatalf("too long: %d", len(got))
	}
	short := requirementChangeNote("原始目标", "规划员", "改用新接口")
	if short != "原始目标\n需求变更（来自 规划员）：改用新接口" {
		t.Fatalf("got %q", short)
	}
}
