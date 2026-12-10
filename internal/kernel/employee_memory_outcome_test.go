package kernel

import (
	"strings"
	"testing"
)

func TestEvolutionMemoryEntryNamesRoundStatusAndReason(t *testing.T) {
	got := evolutionMemoryEntry("自主分析 #165", "failed", "worker_blocked")
	if got != "自主分析 #165 · failed · worker_blocked" {
		t.Fatalf("entry = %q", got)
	}
}

func TestEvolutionMemoryEntryBoundsLongReasons(t *testing.T) {
	got := evolutionMemoryEntry("自主分析 #1", "failed", strings.Repeat("原因\n", 400))
	if _, err := normalizeMemoryEntry(got); err != nil {
		t.Fatalf("bounded entry must be storable: %v (%d bytes)", err, len(got))
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatal("long reason must be visibly truncated")
	}
}

func TestMemoryUpdateIsAMaintenanceTool(t *testing.T) {
	if !isMaintenanceTool("memory_update") {
		t.Fatal("memory_update must be dispatched as a maintenance tool")
	}
}
