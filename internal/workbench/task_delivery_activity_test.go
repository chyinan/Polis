package workbench

import "testing"

func TestActivityProjectsArtifactPublicationAtTaskDelivery(t *testing.T) {
	staged := eventView("company", eventRow{
		Sequence: 1,
		Kind:     "artifact.stage",
		Payload:  `{"id":"artifact-42","status":"staging"}`,
	}, "")
	if staged.Kind != "workspace_updated" || staged.Tone != "info" {
		t.Errorf("staging Kind/Tone = %s/%s, want workspace_updated/info", staged.Kind, staged.Tone)
	}
	if staged.Metadata["runtimeKind"] != "artifact.stage" || staged.Metadata["status"] != "staging" {
		t.Errorf("staging metadata = %v, want artifact.stage and staging", staged.Metadata)
	}
	if len(staged.EvidenceRefs) != 0 {
		t.Errorf("staging EvidenceRefs = %v, want empty", staged.EvidenceRefs)
	}

	published := eventView("company", eventRow{
		Sequence: 2,
		Kind:     "task.delivery",
		Payload:  `{"id":"artifact-42","status":"candidate"}`,
	}, "")
	if published.Kind != "artifact_submitted" || published.Tone != "info" {
		t.Errorf("delivery Kind/Tone = %s/%s, want artifact_submitted/info", published.Kind, published.Tone)
	}
	if published.Subject.Kind != "artifact" || published.Subject.ID != "artifact-42" {
		t.Errorf("delivery Subject = %+v, want artifact with ID artifact-42", published.Subject)
	}
	if published.Metadata["runtimeKind"] != "task.delivery" || published.Metadata["status"] != "candidate" {
		t.Errorf("delivery metadata = %v, want task.delivery and candidate", published.Metadata)
	}
	if len(published.EvidenceRefs) != 1 || published.EvidenceRefs[0] != "artifact-42" {
		t.Errorf("delivery EvidenceRefs = %v, want [artifact-42]", published.EvidenceRefs)
	}
}
