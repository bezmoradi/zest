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
	tabWidth  = 4
	glyphWrap = "↪"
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
			if gap != "" {
				row = gap[1:]
			}
		}
		gap = ""
		pieces := exactRows(row+token, width, width)
		rows = append(rows, pieces[:len(pieces)-1]...)
		row = pieces[len(pieces)-1]
	}
	if len(rows) == 0 && strings.Trim(row, " ") == "" {
		row = row[:width]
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
	cutter := newRowCutter(text)
	width := max(first, 1)
	var rows []string
	for {
		head, wider := cutter.next(width)
		if !wider {
			return append(rows, cutter.text)
		}
		if head == "" {
			_, size := utf8.DecodeRuneInString(cutter.text)
			head = cutter.text[:size]
		}
		rows = append(rows, head)
		cutter.skip(len(head))
		width = max(rest, 1)
	}
}

type rowCutter struct {
	text    string
	escapes bool
}

func newRowCutter(text string) *rowCutter {
	return &rowCutter{text: strings.ToValidUTF8(text, "\uFFFD"), escapes: strings.ContainsAny(text, "\x1b\x7f")}
}

func (c *rowCutter) skip(n int) {
	c.text = c.text[n:]
}

func (c *rowCutter) next(width int) (string, bool) {
	if c.escapes {
		return c.nextWithEscapes(width)
	}
	fits, cells, graphemeCells, emoji := 0, 0, 0, false
	for i := 0; i < len(c.text); {
		size, own := nextCells(c.text[i:], cellMethod)
		grapheme := own
		if cellMethod != ansi.GraphemeWidth && size > 1 {
			_, grapheme = nextCells(c.text[i:], ansi.GraphemeWidth)
		}
		emoji = emoji || strings.Contains(c.text[i:i+size], emojiPresentation)
		cells += own
		graphemeCells += grapheme
		i += size
		used := cells
		if emoji {
			used = graphemeCells
		}
		if used <= width {
			fits = i
		} else if emoji || graphemeCells > width {
			return c.text[:fits], true
		}
	}
	if fits < len(c.text) {
		return c.text[:fits], true
	}
	return "", false
}

func nextCells(text string, method ansi.Method) (size, cells int) {
	switch first := text[0]; {
	case first < ' ':
		return 1, 0
	case first < utf8.RuneSelf && (len(text) == 1 || text[1] < utf8.RuneSelf):
		return 1, 1
	}
	cluster, width := ansi.FirstGraphemeCluster(text, method)
	return len(cluster), width
}

func (c *rowCutter) nextWithEscapes(width int) (string, bool) {
	if cellWidth(c.text) <= width {
		return "", false
	}
	return sharedStart(c.text, cellTruncate(c.text, width, "")), true
}

func sharedStart(a, b string) string {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return a[:i]
		}
	}
	return a[:min(len(a), len(b))]
}

func fit(text string, width int) string {
	width = max(width, 1)
	if cellWidth(text) <= width {
		return text
	}
	return cellTruncate(text, width, ellipsis)
}

func droppingParts(parts []string, width int) string {
	for len(parts) > 1 && cellWidth(strings.Join(parts, separator)) > width {
		parts = parts[:len(parts)-1]
	}
	return fit(strings.Join(parts, separator), width)
}

func firstFitting(texts []string, width int) string {
	for _, text := range texts {
		if cellWidth(text) <= width {
			return text
		}
	}
	return fit(texts[len(texts)-1], width)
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
