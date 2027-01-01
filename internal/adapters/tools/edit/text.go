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

type fit int

const (
	fitsNothing fit = iota
	fitsOnce
	fitsMore
	fitsMixed
)

func replaceIn(text, oldText, newText string) (string, fit) {
	inLF, oldInLF := toLF(text), toLF(oldText)
	at := strings.Index(inLF, oldInLF)
	if at < 0 {
		return "", fitsNothing
	}
	if strings.Contains(inLF[at+1:], oldInLF) {
		return "", fitsMore
	}
	start := lengthBeforeLF(text, at)
	end := start + lengthBeforeLF(text[start:], len(oldInLF))
	place := text[start:end]
	breaks, crlf := strings.Count(place, "\n"), strings.Count(place, "\r\n")
	switch {
	case breaks == 0 && usesCRLF(text), breaks > 0 && crlf == breaks:
		newText = toCRLF(newText)
	case crlf > 0 && place != oldText:
		return "", fitsMixed
	}
	return text[:start] + newText + text[end:], fitsOnce
}

func toLF(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func lengthBeforeLF(text string, length int) int {
	at := 0
	for range length {
		if strings.HasPrefix(text[at:], "\r\n") {
			at++
		}
		at++
	}
	return at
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
