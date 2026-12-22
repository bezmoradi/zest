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

func proseLine(text string) string {
	return escapeLoneBackticks(OneLine(text))
}

func escapeLoneBackticks(text string) string {
	var b strings.Builder
	for text != "" {
		switch text[0] {
		case '`':
			n := backtickRun(text)
			if span := spanLength(text, n); span > 0 {
				n = span
				b.WriteString(text[:n])
			} else {
				b.WriteString(strings.Repeat("\\`", n))
			}
			text = text[n:]
		case '\\':
			n := min(2, len(text))
			b.WriteString(text[:n])
			text = text[n:]
		default:
			n := strings.IndexAny(text, "`\\")
			if n < 0 {
				n = len(text)
			}
			b.WriteString(text[:n])
			text = text[n:]
		}
	}
	return b.String()
}

func spanLength(text string, fence int) int {
	for i := fence; i < len(text); {
		n := backtickRun(text[i:])
		if n == fence {
			return i + n
		}
		i += max(n, 1)
	}
	return 0
}

func backtickRun(text string) int {
	return len(text) - len(strings.TrimLeft(text, "`"))
}
