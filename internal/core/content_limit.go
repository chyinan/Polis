// pattern: Functional Core
package core

// ValidateContentSize 是内容字节数上限的唯一校验入口：
// 空内容返回 TooLarge（与既有语义一致），超过 MaxContent 字节返回 ContentTooLargeError。
func ValidateContentSize(content string) error {
	if len(content) > MaxContent {
		return ContentTooLargeError{Bytes: len(content), Limit: MaxContent}
	}
	if len(content) == 0 {
		return TooLarge
	}
	return nil
}
