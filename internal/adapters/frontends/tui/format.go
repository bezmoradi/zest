package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	tabWidth   = 4
	glyphWrap  = "↪"
	glyphSpace = "·"
)

func elapsedSince(start time.Time) string {
	total := int64(time.Since(start) / time.Second)
	const minute, hour, day = 60, 60 * 60, 24 * 60 * 60
	switch {
	case total < minute:
		return fmt.Sprintf("%ds", max(total, 0))
	case total < hour:
		return fmt.Sprintf("%dm %ds", total/minute, total%minute)
	case total < day:
		return fmt.Sprintf("%dh %dm", total/hour, total%hour/minute)
	}
	return fmt.Sprintf("%dd %dh", total/day, total%day/hour)
}

func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	column := 0
	for _, r := range s {
		switch r {
		case '\t':
			pad := tabWidth - column%tabWidth
			b.WriteString(strings.Repeat(" ", pad))
			column += pad
		case '\n':
			b.WriteRune(r)
			column = 0
		default:
			b.WriteRune(r)
			column += cellWidth(string(r))
		}
	}
	return b.String()
}

func wrapLines(text string, width int) []string {
	width = max(width, 1)
	var out []string
	for line := range strings.SplitSeq(expandTabs(text), "\n") {
		out = append(out, wordRows(line, width)...)
	}
	return out
}

func wordRows(line string, width int) []string {
	if cellWidth(line) <= width {
		return []string{line}
	}
	var rows []string
	row, gap := "", ""
	for _, token := range spaceRuns(line) {
		if strings.HasPrefix(token, " ") {
			if row == "" && len(rows) == 0 {
				row = token
			} else {
				gap = token
			}
			continue
		}
		if cellWidth(row+gap+token) <= width {
			row, gap = row+gap+token, ""
			continue
		}
		if strings.TrimSpace(ansi.Strip(row)) != "" {
			rows = append(rows, row)
			row = ""
		}
		gap = ""
		pieces := exactRows(row+token, width, width)
		rows = append(rows, pieces[:len(pieces)-1]...)
		row = pieces[len(pieces)-1]
	}
	return append(rows, row)
}

func spaceRuns(line string) []string {
	var runs []string
	start := 0
	for i := 1; i <= len(line); i++ {
		if i == len(line) || (line[i] == ' ') != (line[start] == ' ') {
			runs = append(runs, line[start:i])
			start = i
		}
	}
	return runs
}

func exactRows(text string, first, rest int) []string {
	width := max(first, 1)
	var rows []string
	for cellWidth(text) > width {
		head := cellTruncate(text, width, "")
		if head == "" || !strings.HasPrefix(text, head) {
			_, size := utf8.DecodeRuneInString(text)
			head = text[:size]
		}
		rows = append(rows, head)
		text = text[len(head):]
		width = max(rest, 1)
	}
	return append(rows, text)
}

func breakSpaces(row string, continued, broken bool, style, mark lipgloss.Style) []span {
	lead, tail := 0, 0
	if continued {
		lead = len(row) - len(strings.TrimLeft(row, " "))
	}
	if broken {
		tail = len(row[lead:]) - len(strings.TrimRight(row[lead:], " "))
	}
	return []span{
		{strings.Repeat(glyphSpace, lead), mark},
		{row[lead : len(row)-tail], style},
		{strings.Repeat(glyphSpace, tail), mark},
	}
}

func fit(text string, width int) string {
	width = max(width, 1)
	if cellWidth(text) <= width {
		return text
	}
	return cellTruncate(text, width, ellipsis)
}

type span struct {
	text  string
	style lipgloss.Style
}

func spans(parts ...span) string {
	var b strings.Builder
	for _, p := range parts {
		if p.text == "" {
			continue
		}
		b.WriteString(p.style.Render(p.text))
	}
	return b.String()
}

func gutter(lead span, indent string, lines []string, textStyle lipgloss.Style) []string {
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		first := span{indent, lipgloss.NewStyle()}
		if i == 0 {
			first = lead
		}
		out = append(out, spans(first, span{line, textStyle}))
	}
	return out
}

func shortPath(path, home string) string {
	if home == "" || home == "/" {
		return path
	}
	home = filepath.Clean(home)
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

var cellMethod = ansi.WcWidth

func cellWidth(s string) int {
	return cellMethod.StringWidth(s)
}

func cellTruncate(s string, length int, tail string) string {
	return cellMethod.Truncate(s, length, tail)
}

func cellTruncateLeft(s string, length int, prefix string) string {
	return cellMethod.TruncateLeft(s, length, prefix)
}

func measureLikeTerminal(msg tea.ModeReportMsg) {
	if msg.Mode != ansi.ModeUnicodeCore {
		return
	}
	switch msg.Value {
	case ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet:
		cellMethod = ansi.GraphemeWidth
	}
}
