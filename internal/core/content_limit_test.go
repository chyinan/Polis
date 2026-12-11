package core

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateContentSizeBoundaries(t *testing.T) {
	if err := ValidateContentSize(strings.Repeat("a", MaxContent)); err != nil {
		t.Fatalf("恰好 MaxContent 字节应通过: %v", err)
	}
	if err := ValidateContentSize(""); !errors.Is(err, TooLarge) {
		t.Fatalf("空内容应返回 TooLarge, got %v", err)
	}
	err := ValidateContentSize(strings.Repeat("a", MaxContent+1))
	var tooLarge ContentTooLargeError
	if !errors.As(err, &tooLarge) || !errors.Is(err, TooLarge) {
		t.Fatalf("超限应返回 ContentTooLargeError 并匹配 TooLarge, got %v", err)
	}
	if tooLarge.Bytes != MaxContent+1 || tooLarge.Limit != MaxContent {
		t.Fatalf("字节数/上限不正确: %+v", tooLarge)
	}
}

func TestValidateContentSizeCountsBytesNotRunes(t *testing.T) {
	// 1400 个汉字 = 4200 字节，字符数未超限但字节数超限。
	err := ValidateContentSize(strings.Repeat("中", 1400))
	var tooLarge ContentTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Bytes != 4200 {
		t.Fatalf("应按 4200 字节报告超限, got %v", err)
	}
}
