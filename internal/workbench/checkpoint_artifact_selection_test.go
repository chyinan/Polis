package workbench

import "testing"

func TestSelectCurrentCheckpointPrefersArtifactLinkedQualification(t *testing.T) {
	manual := checkpointRow{
		ID:                "ffffffffffffffffffffffffffffffff",
		TaskID:            "task-1",
		SessionID:         "session-1",
		SessionEpoch:      3,
		WorkspaceRevision: 4,
		Kind:              "qualified",
	}
	submitted := manual
	submitted.ID = "11111111111111111111111111111111"
	submitted.ArtifactID = "artifact-1"

	for _, rows := range [][]checkpointRow{{manual, submitted}, {submitted, manual}} {
		selected := selectCurrentCheckpoint(rows)
		if selected.ID != submitted.ID || selected.ArtifactID != "artifact-1" {
			t.Errorf("first checkpoint %q: selected checkpoint %q with artifact %q, want %q with artifact-1",
				rows[0].ID, selected.ID, selected.ArtifactID, submitted.ID)
		}
	}

	older := submitted
	older.WorkspaceRevision = 3
	progress := manual
	progress.ID = "progress-current"
	progress.Kind = "progress"
	if selected := selectCurrentCheckpoint([]checkpointRow{older, progress}); selected.ID != progress.ID {
		t.Errorf("selected checkpoint %q, want current workspace progress %q", selected.ID, progress.ID)
	}
}
