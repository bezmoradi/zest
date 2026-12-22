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

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	tabWidth   = 4
	glyphWrap  = "↪"
	glyphSpace = "·"
)

func elapsedSince(start time.Time) string {
	return agentdomain.FormatElapsed(time.Since(start))
}

func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for line, rest, more := strings.Cut(s, "\n"); ; line, rest, more = strings.Cut(rest, "\n") {
		expandLineTabs(&b, line)
		if !more {
			return b.String()
		}
		b.WriteByte('\n')
	}
}

func expandLineTabs(b *strings.Builder, line string) {
	last := strings.LastIndexByte(line, '\t')
	column := 0
	for _, r := range line[:last+1] {
		if r == '\t' {
			pad := tabWidth - column%tabWidth
			b.WriteString(strings.Repeat(" ", pad))
			column += pad
			continue
		}
		b.WriteRune(r)
		column += cellWidth(string(r))
	}
	writeRunes(b, line[last+1:])
}

func writeRunes(b *strings.Builder, s string) {
	if utf8.ValidString(s) {
		b.WriteString(s)
		return
	}
	for _, r := range s {
		b.WriteRune(r)
	}
}

func wrapLines(text string, width int) []string {
	return wrapRows(text, width, false)
}

func wrapKeepingSpaces(text string, width int) []string {
	return wrapRows(text, width, true)
}

func wrapRows(text string, width int, keepSpaces bool) []string {
	width = max(width, 1)
	var out []string
	for line := range strings.SplitSeq(expandTabs(text), "\n") {
		out = append(out, wordRows(line, width, keepSpaces)...)
	}
	return out
}

func wordRows(line string, width int, keepSpaces bool) []string {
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
			if keepSpaces && gap != "" {
				row = gap[1:]
			}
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

const firstRowWindow = 64

func exactRows(text string, first, rest int) []string {
	if strings.ContainsAny(text, "\x1b\x7f") || !utf8.ValidString(text) {
		return exactRowsWhole(text, first, rest)
	}
	lastEmoji := strings.LastIndex(text, emojiPresentation)
	width := max(first, 1)
	var rows []string
	for {
		method := cellMethod
		if lastEmoji >= 0 {
			method = ansi.GraphemeWidth
		}
		head, wider := nextRow(text, width, method)
		if !wider {
			return append(rows, text)
		}
		rows = append(rows, head)
		text = text[len(head):]
		lastEmoji -= len(head)
		width = max(rest, 1)
	}
}

func nextRow(text string, width int, method ansi.Method) (string, bool) {
	for size := 4*width + firstRowWindow; ; size *= 2 {
		cut := alwaysBreaksAt(text, min(size, len(text)))
		window := text[:cut]
		if method.StringWidth(window) <= width {
			if cut == len(text) {
				return "", false
			}
			continue
		}
		head := method.Truncate(window, width, "")
		if head == "" {
			_, size := utf8.DecodeRuneInString(text)
			head = text[:size]
		}
		if len(head) < len(window) || cut == len(text) {
			return head, true
		}
	}
}

func alwaysBreaksAt(text string, from int) int {
	for from < len(text) && !utf8.RuneStart(text[from]) {
		from++
	}
	if from == 0 || from >= len(text) {
		return len(text)
	}
	prev, _ := utf8.DecodeLastRuneInString(text[:from])
	for i := from; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if standsAlone(prev) && standsAlone(r) {
			return i
		}
		prev = r
		i += size
	}
	return len(text)
}

func standsAlone(r rune) bool {
	for _, span := range aloneRunes {
		if r >= span[0] && r <= span[1] {
			return true
		}
	}
	return false
}

var aloneRunes = [][2]rune{{' ', '~'}, {0x3041, 0x3096}, {0x30a1, 0x30fa}, {0x4e00, 0x9fff}, {0xac00, 0xd7a3}, {0xff01, 0xff5e}}

func exactRowsWhole(text string, first, rest int) []string {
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

func problemRows(th theme, text string, width int) []string {
	return gutter(span{glyphError + " ", th.danger.Bold(true)}, "  ", wrapLines(text, width-2), th.danger)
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

const emojiPresentation = "\uFE0F"

func methodFor(s string) ansi.Method {
	if strings.Contains(s, emojiPresentation) {
		return ansi.GraphemeWidth
	}
	return cellMethod
}

func cellWidth(s string) int {
	return methodFor(s).StringWidth(s)
}

func cellTruncate(s string, length int, tail string) string {
	return methodFor(s).Truncate(s, length, tail)
}

func cellTruncateLeft(s string, length int, prefix string) string {
	return methodFor(s).TruncateLeft(s, length, prefix)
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
