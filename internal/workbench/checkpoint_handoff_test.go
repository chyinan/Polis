package workbench

import "testing"

func TestSelectCurrentCheckpointAfterSupervisorHandoff(t *testing.T) {
	old := checkpointRow{
		ID: "z-old", TaskID: "plan-1", EmployeeID: "emp-old", SessionID: "session-old",
		SessionState: "stopped", SessionEpoch: 12, WorkspaceRevision: 4, Kind: "progress",
	}
	for _, state := range []string{"active", "reconcile_required"} {
		t.Run(state, func(t *testing.T) {
			successor := checkpointRow{
				ID: "a-new", TaskID: "plan-1", EmployeeID: "emp-new", SessionID: "session-new",
				SessionState: state, SessionEpoch: 2, WorkspaceRevision: 4, Kind: "progress",
			}
			for _, rows := range [][]checkpointRow{{old, successor}, {successor, old}} {
				got := selectCurrentCheckpoint(rows)
				if got.ID != successor.ID || got.EmployeeID != successor.EmployeeID || got.SessionID != successor.SessionID {
					t.Errorf("input starts with %q: selected checkpoint %q from %s/%s, want %q from %s/%s",
						rows[0].ID, got.ID, got.EmployeeID, got.SessionID, successor.ID, successor.EmployeeID, successor.SessionID)
				}
			}
		})
	}
	t.Run("history_only", func(t *testing.T) {
		got := selectCurrentCheckpoint([]checkpointRow{old})
		if got.ID != old.ID {
			t.Errorf("selected checkpoint %q, want %q", got.ID, old.ID)
		}
	})
}
