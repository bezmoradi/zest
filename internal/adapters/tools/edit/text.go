package edit

import "strings"

func usesCRLF(text string) bool {
	i := strings.IndexByte(text, '\n')
	return i > 0 && text[i-1] == '\r'
}

func toCRLF(s string) string {
	var b strings.Builder
	b.Grow(len(s) + strings.Count(s, "\n"))
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			b.WriteString("\r\n")
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func countMatches(text, sub string) int {
	n := 0
	for i := 0; ; {
		j := strings.Index(text[i:], sub)
		if j < 0 {
			return n
		}
		n++
		i += j + 1
	}
}

func replaceOnce(text, old, replacement string) string {
	i := strings.Index(text, old)
	return text[:i] + replacement + text[i+len(old):]
}
