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
	return escapeMarks(OneLine(text))
}

func escapeMarks(text string) string {
	var b strings.Builder
	lastLink := strings.LastIndex(text, "](")
	before := byte(' ')
	for at := 0; at < len(text); {
		n := 1
		switch c := text[at]; c {
		case '`':
			n = backtickRun(text[at:])
			if span := spanLength(text[at:], n); span > 0 {
				n = span
				b.WriteString(text[at : at+n])
			} else {
				b.WriteString(strings.Repeat("\\`", n))
			}
		case '\\':
			n = min(2, len(text)-at)
			b.WriteString(text[at : at+n])
			if n == 1 {
				b.WriteByte(c)
			}
		case '_', '*', '~':
			n = len(text[at:]) - len(strings.TrimLeft(text[at:], string(c)))
			after := byte(' ')
			if at+n < len(text) {
				after = text[at+n]
			}
			if marksText(c, n, before, after) {
				b.WriteString(strings.Repeat("\\"+string(c), n))
			} else {
				b.WriteString(text[at : at+n])
			}
		case '[', '<':
			if c == '[' && at < lastLink || c == '<' && opensTag(text[at+1:]) {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
		before = text[at+n-1]
		at += n
	}
	return b.String()
}

func marksText(mark byte, count int, before, after byte) bool {
	switch {
	case before == ' ' && after == ' ':
		return false
	case mark == '_':
		return !wordByte(before) || !wordByte(after)
	case mark == '~':
		return count == 2
	}
	return true
}

func opensTag(rest string) bool {
	return rest != "" && (wordByte(rest[0]) || strings.IndexByte("/!?", rest[0]) >= 0)
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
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
