package kernel

import (
	"strings"
	"testing"
)

// 自主分析简报必须指向仓库中真实存在的文档（README.md、AGENTS.md），
// docs/ 与 spec/ 只作为"存在时"的补充来源。
func TestEvolutionInspectionBriefNamesExistingSources(t *testing.T) {
	brief := evolutionInspectionBrief("", "")
	for _, want := range []string{"README.md", "AGENTS.md", "存在时"} {
		if !strings.Contains(brief, want) {
			t.Errorf("evolution inspection brief lacks %q", want)
		}
	}
}

func TestEvolutionInspectionBriefKeepsHistorySections(t *testing.T) {
	brief := evolutionInspectionBrief("prev-record", "digest-line")
	for _, want := range []string{"近期结果统计\ndigest-line", "近期检查记录\nprev-record"} {
		if !strings.Contains(brief, want) {
			t.Errorf("evolution inspection brief lacks %q", want)
		}
	}
}
