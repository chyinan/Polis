package provider

import (
	"context"
	"os"
	"testing"
)

func TestLiveQQLiaison(t *testing.T) {
	if os.Getenv("POLIS_TEST_QQ_LIAISON") != "1" {
		t.Skip("local model opt-in")
	}
	ctx := context.Background()
	cfg, err := ResolveLocalCodexRuntime(ctx, CodexRuntimeConfig{Model: "gpt-6-luna", ToolCallLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	kind, recipient, err := RouteQQ(ctx, cfg, "Roster: lead 规划工程师，dev 后端工程师向 lead 汇报。老板：请让规划工程师安排团队修复任务详情页中文截断的问题。")
	if err != nil || kind != "task" || recipient != "lead" {
		t.Fatalf("%s %s %v", kind, recipient, err)
	}
}
