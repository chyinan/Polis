package kernel

import (
	"slices"
	"strings"
	"testing"

	"polis/internal/codex"
	"polis/internal/core"
)

func TestProductProgressCheckpointWithoutValidationReceipt(t *testing.T) {
	const input = `{"kind":"progress","summary":"候选验证失败","facts":["候选未通过回归测试"],"decisions":["保留现场供接班人继续"],"rejected":[],"failed_checks":["候选回归测试失败"],"next_action":"检查失败断言并修复候选实现","evidence_refs":[]}`
	checkpoint, rejection, code := parseProductCheckpointRequest([]byte(input))
	if code != "" {
		t.Fatalf("progress with empty evidence_refs rejected: code=%q rejection=%+v", code, rejection)
	}
	if checkpoint.Kind != CheckpointProgress || len(checkpoint.EvidenceRefs) != 0 ||
		!slices.Equal(checkpoint.FailedChecks, []string{"候选回归测试失败"}) ||
		checkpoint.NextAction != "检查失败断言并修复候选实现" {
		t.Fatalf("unexpected parsed progress checkpoint: %+v", checkpoint)
	}

	qualified := strings.Replace(input, `"kind":"progress"`, `"kind":"qualified"`, 1)
	_, rejection, code = parseProductCheckpointRequest([]byte(qualified))
	if code != core.Malformed || rejection.FailingField != "evidence_refs" || rejection.ActualCategory != "empty_array" {
		t.Fatalf("qualified checkpoint should reject empty evidence_refs: code=%q rejection=%+v", code, rejection)
	}

	for _, raw := range codex.MaintenanceTaskTools("", false) {
		tool := raw.(map[string]any)
		if tool["name"] != "polis_work_checkpoint" {
			continue
		}
		schema := tool["inputSchema"].(map[string]any)
		properties := schema["properties"].(map[string]any)
		evidence := properties["evidence_refs"].(map[string]any)
		minItems, hasMinimum := evidence["minItems"]
		if evidence["type"] != "array" || (hasMinimum && minItems != 0) ||
			!slices.Contains(schema["required"].([]string), "evidence_refs") {
			t.Fatalf("maintenance schema must accept an explicitly empty evidence_refs array: %#v", schema)
		}
		return
	}
	t.Fatal("maintenance execution tools lack polis_work_checkpoint")
}
