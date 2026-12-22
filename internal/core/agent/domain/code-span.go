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

const noBlockMark = -1

func proseLine(text string) string {
	return escapeMarks(OneLine(text), noBlockMark)
}

func escapeMarks(text string, blockMark int) string {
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
			b.WriteByte(c)
			if at+1 == len(text) || asciiPunct(text[at+1]) {
				b.WriteByte(c)
			}
			if marks := backtickRun(text[at+1:]); marks > 0 {
				b.WriteString(strings.Repeat("\\`", marks))
				n += marks
			}
		case '_', '*', '~':
			n = len(text[at:]) - len(strings.TrimLeft(text[at:], string(c)))
			after := byte(' ')
			if at+n < len(text) {
				after = text[at+n]
			}
			if at == blockMark || marksText(c, n, before, after) {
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
			if at == blockMark {
				b.WriteByte('\\')
			}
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

func asciiPunct(c byte) bool {
	return c > ' ' && c < 0x7f && !wordByte(c)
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
