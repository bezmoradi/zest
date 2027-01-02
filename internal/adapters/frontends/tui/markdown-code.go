package tui

import (
	"strings"
	"unicode/utf8"
)

const minCodeWidth = 2

func codeRows(lang string, lines []string, final bool, l *look, width int) []string {
	return l.codeBlock(width, func(width int) []string {
		var out []string
		for _, line := range codeLines(lang, lines, final, l) {
			out = append(out, hardWrap(line, width)...)
		}
		return out
	})
}

func codeLines(lang string, lines []string, final bool, l *look) [][]span {
	if highlighted, ok := highlightedLines(lang, lines, final, l); ok {
		return highlighted
	}
	out := make([][]span, len(lines))
	for i, line := range lines {
		out[i] = append(out[i], l.code(plainCode, line))
	}
	return out
}

func hardWrap(line []span, width int) []string {
	var rows []string
	var b strings.Builder
	used := 0
	endRow := func() {
		rows = append(rows, b.String())
		b.Reset()
		used = 0
	}
	for _, s := range line {
		text := s.text
		for text != "" {
			head := text
			if cellWidth(text) > width-used {
				head = cellTruncate(text, width-used, "")
				if head == "" || !strings.HasPrefix(text, head) {
					if used > 0 {
						endRow()
						continue
					}
					_, n := utf8.DecodeRuneInString(text)
					head = text[:n]
				}
			}
			b.WriteString(s.drawn(head))
			used += cellWidth(head)
			text = text[len(head):]
			if text != "" {
				endRow()
			}
		}
	}
	return append(rows, b.String())
}
