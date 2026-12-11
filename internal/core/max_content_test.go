package core

import (
	"errors"
	"strings"
	"testing"
)

// MaxContent 是内容上限的单一事实来源，数值必须保持 4096 字节，
// 与数据库迁移中的 CHECK 约束一致。
func TestMaxContentIsSingleSourceOfTruth(t *testing.T) {
	if MaxContent != 4096 {
		t.Fatalf("MaxContent = %d，期望 4096", MaxContent)
	}
}

// 超限错误按字节报告 MaxContent，并且仍可匹配 TooLarge。
func TestContentTooLargeErrorReportsMaxContent(t *testing.T) {
	err := error(ContentTooLargeError{Bytes: MaxContent + 1, Limit: MaxContent})
	if !errors.Is(err, TooLarge) {
		t.Fatalf("错误应匹配 TooLarge: %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "4097") || !strings.Contains(msg, "4096") {
		t.Fatalf("错误信息 %q 应包含实际字节数 4097 和上限 4096", msg)
	}
}
