package workbench

import "testing"

func TestSelectCurrentCheckpointPrefersHigherGenerationSuccessorOverUnstoppedPredecessor(t *testing.T) {
	old := checkpointRow{
		ID: "a-old", TaskID: "task-1", SessionID: "s-old", EmployeeID: "emp-old",
		SessionState: "reconcile_required", SessionGeneration: 1, SessionEpoch: 7,
		WorkspaceRevision: 3, Kind: "progress",
	}
	successor := checkpointRow{
		ID: "b-new", TaskID: "task-1", SessionID: "s-new", EmployeeID: "emp-new",
		SessionState: "stopped", SessionGeneration: 2, SessionEpoch: 1,
		WorkspaceRevision: 5, Kind: "qualified", ArtifactID: "artifact-2",
	}

	t.Run("successor_generation_wins", func(t *testing.T) {
		for _, rows := range [][]checkpointRow{{old, successor}, {successor, old}} {
			got := selectCurrentCheckpoint(rows)
			if got.ID != successor.ID || got.SessionID != successor.SessionID || got.EmployeeID != successor.EmployeeID {
				t.Errorf("input starts with %q: selected checkpoint %q from %s/%s, want %q from %s/%s",
					rows[0].ID, got.ID, got.EmployeeID, got.SessionID, successor.ID, successor.EmployeeID, successor.SessionID)
			}
		}
	})

	t.Run("same_generation_keeps_active_session_first", func(t *testing.T) {
		active := old
		active.ID = "a-active"
		active.SessionID = "s-active"
		active.SessionState = "active"
		active.SessionGeneration = 1
		stopped := successor
		stopped.SessionGeneration = 1
		for _, rows := range [][]checkpointRow{{active, stopped}, {stopped, active}} {
			got := selectCurrentCheckpoint(rows)
			if got.ID != active.ID || got.SessionID != active.SessionID {
				t.Errorf("input starts with %q: selected checkpoint %q from %s, want active %q from %s",
					rows[0].ID, got.ID, got.SessionID, active.ID, active.SessionID)
			}
		}
	})
}
