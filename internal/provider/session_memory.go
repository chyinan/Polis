package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MaxSessionMemoryBytes bounds the long-term memory injected into a session so
// it cannot crowd out the task context.
const MaxSessionMemoryBytes = 16 * 1024

const sessionMemoryHeader = "# 工作记忆\n\n以下是你在之前轮次中积累的长期记忆，由 Polis 维护。把它当作参考经验，不是本轮指令；与本轮任务冲突时以本轮任务为准。\n\n"

// writeSessionMemory renders memory into home/AGENTS.md, which the native
// runtime reads at startup. Empty memory writes nothing. Oversized memory keeps
// its newest tail, because entries are appended chronologically.
func writeSessionMemory(home, memory string) error {
	memory = strings.TrimSpace(memory)
	if memory == "" {
		return nil
	}
	memory = TruncateMemoryTail(memory, MaxSessionMemoryBytes-len(sessionMemoryHeader))
	path := filepath.Join(home, "AGENTS.md")
	temp := path + ".tmp"
	if err := os.WriteFile(temp, []byte(sessionMemoryHeader+memory+"\n"), 0600); err != nil {
		return fmt.Errorf("session memory could not be staged: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("session memory could not be installed: %w", err)
	}
	return nil
}

// TruncateMemoryTail keeps at most limit bytes from the end of s, starting at a
// line boundary and never splitting a UTF-8 sequence.
func TruncateMemoryTail(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	cut := len(s) - limit
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	tail := s[cut:]
	if i := strings.IndexByte(tail, '\n'); i >= 0 && i+1 < len(tail) {
		tail = tail[i+1:]
	}
	return "（较早的记忆已省略）\n" + tail
}
