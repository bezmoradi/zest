package tui

import (
	"strings"
	"unicode/utf8"
)

const (
	codeIndent   = "  "
	minCodeWidth = 2
)

func codeRows(lang string, lines []string, final bool, th theme, width int) []string {
	indent := codeIndent
	if width-len(indent) < minCodeWidth {
		indent = ""
	}
	room := max(width-len(indent), 1)
	var out []string
	for _, line := range codeLines(lang, lines, final, th) {
		for _, row := range hardWrap(line, room) {
			if row == "" {
				out = append(out, "")
				continue
			}
			out = append(out, indent+row)
		}
	}
	return out
}

func codeLines(lang string, lines []string, final bool, th theme) [][]span {
	if highlighted, ok := highlightedLines(lang, lines, final, th); ok {
		return highlighted
	}
	out := make([][]span, len(lines))
	for i, line := range lines {
		out[i] = []span{{line, th.code}}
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
			b.WriteString(s.style.Render(head))
			used += cellWidth(head)
			text = text[len(head):]
			if text != "" {
				endRow()
			}
		}
	}
	return append(rows, b.String())
}
