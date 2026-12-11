package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	tabSpaces  = "    "
	glyphWrap  = "↪"
	glyphSpace = "·"
)

func expandTabs(s string) string {
	return strings.ReplaceAll(s, "\t", tabSpaces)
}

func wrapLines(text string, width int) []string {
	width = max(width, 1)
	var out []string
	for line := range strings.SplitSeq(expandTabs(text), "\n") {
		out = append(out, strings.Split(ansi.Wrap(line, width, ""), "\n")...)
	}
	return out
}

func exactRows(text string, first, rest int) []string {
	width := max(first, 1)
	var rows []string
	for ansi.StringWidth(text) > width {
		head := ansi.Truncate(text, width, "")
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
	if ansi.StringWidth(text) <= width {
		return text
	}
	return ansi.Truncate(text, width, ellipsis)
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

func totalTokens(u conversation.Usage) int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWrite5mTokens + u.CacheWrite1hTokens
}

func shortCount(n int64) string {
	switch {
	case n < 1_000:
		return fmt.Sprintf("%d", n)
	case n < 100_000:
		return fmt.Sprintf("%d.%dk", n/1_000, n%1_000/100)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", n/1_000)
	default:
		return fmt.Sprintf("%d.%dM", n/1_000_000, n%1_000_000/100_000)
	}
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
