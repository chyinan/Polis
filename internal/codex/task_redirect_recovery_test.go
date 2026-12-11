package codex

import "testing"

// After a context compaction the recovery packet only names registered tools,
// so task_redirect must be registered or it would be reported as
// unregistered_tool.
func TestCompactionRecoveryRegistersTaskRedirect(t *testing.T) {
	recovery, err := NewCompactionRecovery(t.TempDir(), "f91cbd1f80d4538780e78522358c0368")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"task_redirect", "task_delegate", "work_current"} {
		if !recovery.registered[name] {
			t.Fatalf("compaction recovery does not register %s", name)
		}
	}
}
