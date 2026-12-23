package domain

import "strings"

const HiddenKey = "[Zest's API key, hidden]"

func BeforeHiddenKey(text string, at int) int {
	if start, ok := hiddenKeyAt(text, at); ok {
		return start
	}
	return at
}

func AfterHiddenKey(text string, at int) int {
	if start, ok := hiddenKeyAt(text, at); ok {
		return start + len(HiddenKey)
	}
	return at
}

func hiddenKeyAt(text string, at int) (int, bool) {
	reach := min(at+len(HiddenKey)-1, len(text))
	start := strings.LastIndex(text[:reach], HiddenKey)
	return start, start >= 0 && start+len(HiddenKey) > at
}
