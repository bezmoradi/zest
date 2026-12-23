package edit

import (
	"strings"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

func cutMark(content []byte) (string, string) {
	if text, marked := strings.CutPrefix(string(content), execution.ByteOrderMark); marked {
		return execution.ByteOrderMark, text
	}
	return "", string(content)
}

func usesCRLF(text string) bool {
	i := strings.IndexByte(text, '\n')
	return i > 0 && text[i-1] == '\r'
}

func match(text, oldText, newText string) (string, string, int) {
	type form struct{ old, replacement string }
	given, crlf := form{oldText, newText}, form{toCRLF(oldText), toCRLF(newText)}
	forms := []form{given, crlf}
	if usesCRLF(text) {
		forms = []form{crlf, given}
	}
	if !strings.Contains(text, "\r\n") {
		forms = forms[:1]
	}
	for _, f := range forms {
		if matchesUpToTwo(text, f.old) == 1 {
			return f.old, f.replacement, 1
		}
	}
	return oldText, newText, matchesUpToTwo(text, forms[0].old)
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

func matchesUpToTwo(text, sub string) int {
	first := strings.Index(text, sub)
	switch {
	case first < 0:
		return 0
	case strings.Contains(text[first+1:], sub):
		return 2
	}
	return 1
}

func replaceOnce(text, old, replacement string) string {
	i := strings.Index(text, old)
	return text[:i] + replacement + text[i+len(old):]
}
