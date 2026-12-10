package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSessionMemoryEmptyWritesNothing(t *testing.T) {
	home := t.TempDir()
	if err := writeSessionMemory(home, "  \n"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("AGENTS.md should not exist, stat err = %v", err)
	}
}

func TestSessionMemoryIsInstalledAsAgentsFile(t *testing.T) {
	home := t.TempDir()
	if err := writeSessionMemory(home, "- #165 worker_blocked：37 分钟未提交验证"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(home, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), sessionMemoryHeader) || !strings.Contains(string(raw), "#165 worker_blocked") {
		t.Fatalf("unexpected AGENTS.md: %q", raw)
	}
	if _, err := os.Stat(filepath.Join(home, "AGENTS.md.tmp")); !os.IsNotExist(err) {
		t.Fatal("staging file was left behind")
	}
}

func TestSessionMemoryKeepsNewestTailWithinLimit(t *testing.T) {
	home := t.TempDir()
	var b strings.Builder
	for i := 0; b.Len() < 3*MaxSessionMemoryBytes; i++ {
		b.WriteString("- 记忆条目 ")
		b.WriteString(strings.Repeat("x", i%40))
		b.WriteString("\n")
	}
	b.WriteString("- 最新条目")
	if err := writeSessionMemory(home, b.String()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(home, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > MaxSessionMemoryBytes+64 {
		t.Fatalf("AGENTS.md is %d bytes, limit %d", len(raw), MaxSessionMemoryBytes)
	}
	if !utf8.Valid(raw) || !strings.Contains(string(raw), "最新条目") || !strings.Contains(string(raw), "较早的记忆已省略") {
		t.Fatal("truncation must keep valid UTF-8, the newest entry and an omission marker")
	}
}
