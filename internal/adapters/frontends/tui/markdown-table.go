package tui

import (
	"path/filepath"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

type tableAlign int

const (
	alignLeft tableAlign = iota
	alignCenter
	alignRight
)

const (
	tableGap         = " │ "
	tableCross       = "─┼─"
	minTableColumn   = 4
	tableUnwrapWidth = 1 << 20
)

var tableSeparator = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)

func (b *tableBlock) render(th theme, width int) []string {
	if len(b.lines) < 2 || !tableSeparator.MatchString(b.lines[1]) {
		return wrapLines(strings.Join(b.lines, "\n"), width)
	}
	aligns := tableAligns(tableCells(b.lines[1]))
	header := fitCells(tableCells(b.lines[0]), len(aligns))
	rows := make([][]string, 0, len(b.lines)-2)
	for _, line := range b.lines[2:] {
		rows = append(rows, fitCells(tableCells(line), len(aligns)))
	}
	widths := naturalWidths(header, rows, th)
	room := width - cellWidth(tableGap)*(len(widths)-1)
	floors := wordWidths(header, rows, th)
	if sum(floors) > room || room < minTableColumn*len(widths) {
		return stackedTable(header, rows, th, width)
	}
	shrinkColumns(widths, floors, room)
	out := tableRow(header, widths, aligns, th.strong, th)
	rule := make([]string, len(widths))
	for i, w := range widths {
		rule[i] = strings.Repeat(ruleChar, w)
	}
	out = append(out, th.rule.Render(strings.Join(rule, tableCross)))
	for _, row := range rows {
		out = append(out, tableRow(row, widths, aligns, th.plain, th)...)
	}
	return out
}

func tableCells(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	if strings.HasSuffix(s, "|") && !strings.HasSuffix(s, `\|`) {
		s = s[:len(s)-1]
	}
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '|':
			cell.WriteByte('|')
			i++
		case s[i] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(s[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func tableAligns(cells []string) []tableAlign {
	out := make([]tableAlign, len(cells))
	for i, c := range cells {
		left, right := strings.HasPrefix(c, ":"), strings.HasSuffix(c, ":")
		switch {
		case left && right:
			out[i] = alignCenter
		case right:
			out[i] = alignRight
		}
	}
	return out
}

func fitCells(cells []string, n int) []string {
	if len(cells) >= n {
		return cells[:n]
	}
	return append(cells, make([]string, n-len(cells))...)
}

func naturalWidths(header []string, rows [][]string, th theme) []int {
	widths := make([]int, len(header))
	for _, row := range append([][]string{header}, rows...) {
		for i, cell := range row {
			for _, line := range wrapSpans(inlineSpans(cell, th.plain, th), tableUnwrapWidth) {
				widths[i] = max(widths[i], cellWidth(line))
			}
		}
	}
	for i := range widths {
		widths[i] = max(widths[i], 1)
	}
	return widths
}

func wordWidths(header []string, rows [][]string, th theme) []int {
	widths := make([]int, len(header))
	for _, row := range append([][]string{header}, rows...) {
		for i, cell := range row {
			var text strings.Builder
			for _, s := range inlineSpans(cell, th.plain, th) {
				text.WriteString(s.text)
			}
			for word := range strings.FieldsSeq(text.String()) {
				for part := range strings.SplitAfterSeq(word, string(filepath.Separator)) {
					for _, unit := range breakUnits(part) {
						widths[i] = max(widths[i], cellWidth(unit))
					}
				}
			}
		}
	}
	return widths
}

func sum(widths []int) int {
	total := 0
	for _, w := range widths {
		total += w
	}
	return total
}

func shrinkColumns(widths, floors []int, room int) {
	for total := sum(widths); total > room; total-- {
		widest := -1
		for i, w := range widths {
			if w > floors[i] && (widest < 0 || w > widths[widest]) {
				widest = i
			}
		}
		widths[widest]--
	}
}

func tableRow(cells []string, widths []int, aligns []tableAlign, style lipgloss.Style, th theme) []string {
	wrapped := make([][]string, len(cells))
	height := 1
	for i, cell := range cells {
		wrapped[i] = wrapSpans(inlineSpans(cell, style, th), widths[i])
		height = max(height, len(wrapped[i]))
	}
	gap := th.rule.Render(tableGap)
	out := make([]string, height)
	for line := range height {
		parts := make([]string, len(cells))
		for i := range cells {
			text := ""
			if line < len(wrapped[i]) {
				text = wrapped[i][line]
			}
			parts[i] = alignCell(text, widths[i], aligns[i], i == len(cells)-1)
		}
		out[line] = strings.TrimRight(strings.Join(parts, gap), " ")
	}
	return out
}

func alignCell(text string, width int, align tableAlign, last bool) string {
	room := max(width-cellWidth(text), 0)
	left := 0
	switch align {
	case alignRight:
		left = room
	case alignCenter:
		left = room / 2
	}
	right := room - left
	if last {
		right = 0
	}
	return strings.Repeat(" ", left) + text + strings.Repeat(" ", right)
}

func stackedTable(header []string, rows [][]string, th theme, width int) []string {
	var out []string
	for r, row := range rows {
		if r > 0 {
			out = append(out, "")
		}
		for i, cell := range row {
			label := []span{{text: header[i] + ":", style: th.strong}, {text: " ", style: th.plain}}
			out = append(out, wrapSpans(append(label, inlineSpans(cell, th.plain, th)...), width)...)
		}
	}
	return out
}
