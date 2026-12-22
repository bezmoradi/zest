package domain

import "strings"

func CodeSpan(text string) string {
	if text == "" {
		return ""
	}
	longest, current := 0, 0
	for _, r := range text {
		if r != '`' {
			current = 0
			continue
		}
		current++
		longest = max(longest, current)
	}
	fence := strings.Repeat("`", longest+1)
	padded := strings.HasPrefix(text, " ") && strings.HasSuffix(text, " ") && strings.TrimSpace(text) != ""
	if padded || strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return fence + text + fence
}

func asCode(show func(string) string) func(string) string {
	return func(name string) string { return CodeSpan(show(name)) }
}
