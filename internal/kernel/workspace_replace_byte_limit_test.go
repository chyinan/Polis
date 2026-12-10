package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"polis/internal/core"
)

// 回归测试：中文内容在字符数上满足 schema 的 maxLength，但超过 4096 字节时，
// 必须保留 INPUT_TOO_LARGE 错误码并在 Detail 中说明实际字节数和字节上限。
func TestWorkspaceReplaceMultibyteOverLimitReportsByteSize(t *testing.T) {
	content := strings.Repeat("中", 1400)
	if len(content) != 4200 {
		t.Fatalf("测试前提错误：内容字节数 = %d，期望 4200", len(content))
	}
	raw, err := json.Marshal(map[string]any{
		"expected_digest":   strings.Repeat("a", 64),
		"expected_revision": 1,
		"content":           content,
	})
	if err != nil {
		t.Fatal(err)
	}
	tools := EmployeeTools{Kernel: &Kernel{}, ProductSurface: true}
	result := tools.executeTool(context.Background(), "workspace_replace", "tool-byte-limit", raw)
	if result.Error != "INPUT_TOO_LARGE" {
		t.Fatalf("Error = %q，期望 INPUT_TOO_LARGE（Detail=%q）", result.Error, result.Detail)
	}
	if !strings.Contains(result.Detail, "4200") || !strings.Contains(result.Detail, "4096") {
		t.Fatalf("Detail = %q，期望包含实际字节数 4200 和上限 4096", result.Detail)
	}
	if result.Error != core.TooLarge.Error() {
		t.Fatalf("错误码必须保持为 core.TooLarge，实际 %q", result.Error)
	}
}
