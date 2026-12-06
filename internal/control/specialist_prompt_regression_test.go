package control

import (
	"strings"
	"testing"

	"polis/internal/kernel"
)

func TestSoloSpecialistPromptAllowsIndependentVerdict(t *testing.T) {
	for _, phase := range []string{"impact", "acceptance"} {
		worker := providerWorker{flowTask: kernel.Task{
			FlowPhase: phase,
			FlowNote:  "Review emp-backend's deliverable. Mission: Fix reporting.\nWork order: Check the candidate.\nSubmission:\nImplemented.",
		}}
		prompt := worker.assignmentPrompt("")
		for _, tool := range []string{"peer_send", "peer_receive"} {
			if strings.Contains(prompt, tool) {
				t.Errorf("%s solo prompt requires coordination via %s", phase, tool)
			}
		}
		for _, instruction := range []string{"task_submit", "Use decision=approve or revise", "submit your verdict independently"} {
			if !strings.Contains(prompt, instruction) {
				t.Errorf("%s solo prompt lacks %q", phase, instruction)
			}
		}
	}
}
