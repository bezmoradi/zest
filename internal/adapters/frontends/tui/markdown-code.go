package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const codeIndent = "  "

func codeRows(lang string, lines []string, th theme, width int) []string {
	room := max(width-len(codeIndent), 1)
	var out []string
	for _, line := range codeLines(lang, lines, th) {
		for _, row := range hardWrap(line, room) {
			if row == "" {
				out = append(out, "")
				continue
			}
			out = append(out, codeIndent+row)
		}
	}
	return out
}

func codeLines(lang string, lines []string, th theme) [][]span {
	if highlighted, ok := highlightedLines(lang, lines, th); ok {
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
			if ansi.StringWidth(text) > width-used {
				head = ansi.Truncate(text, width-used, "")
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
			used += ansi.StringWidth(head)
			text = text[len(head):]
			if text != "" {
				endRow()
			}
		}
	}
	return append(rows, b.String())
}
