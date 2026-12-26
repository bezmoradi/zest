package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	detailEmpty     = "no tool output yet in this session"
	detailChrome    = 2
	lastOutputTitle = "Last tool output"
)

var detailKeys = []string{
	"↑↓ PgUp PgDn Home End to scroll · Esc or Ctrl+O to close",
	"↑↓ to scroll · Esc to close",
	"Esc to close",
}

type detailView struct {
	title string
	lines []string
	rows  []detailRow
	width int
	top   int
}

type detailRow struct {
	line int
	text string
}

type lastOutput struct {
	title   string
	content string
}

func (m *model) noteOutput(title, content string) {
	m.last = &lastOutput{title: title, content: content}
}

func (m *model) outputTitle(callID string) string {
	if command, ok := m.callCommands[callID]; ok {
		delete(m.callCommands, callID)
		return glyphCommand + " " + command
	}
	return sideMargin + lastOutputTitle
}

func (m *model) openDetail() tea.Cmd {
	if m.last == nil {
		return m.setHint(detailEmpty, true)
	}
	text := m.sanitize(m.last.content)
	m.detail = &detailView{title: m.revealLine(m.last.title), lines: strings.Split(text, "\n")}
	return nil
}

func (m *model) detailRows() int {
	return max(m.frameRows()-detailChrome, 1)
}

func (m *model) detailKey(stroke string) tea.Cmd {
	d := m.detail
	rows := m.detailRows()
	m.layOutDetail()
	last := max(len(d.rows)-rows, 0)
	switch stroke {
	case "esc", "ctrl+o":
		return m.closeDetail()
	case "ctrl+c":
		closed := m.closeDetail()
		if m.run == nil && m.input.Value() != "" {
			return closed
		}
		return tea.Batch(closed, m.interrupt())
	case "up":
		d.top--
	case "down":
		d.top++
	case "pgup":
		d.top -= rows
	case "pgdown":
		d.top += rows
	case "home":
		d.top = 0
	case "end":
		d.top = last
	}
	d.top = min(max(d.top, 0), last)
	return nil
}

func (m *model) layOutDetail() {
	d := m.detail
	if d.width == m.width {
		return
	}
	topLine := 0
	if d.top < len(d.rows) {
		topLine = d.rows[d.top].line
	}
	d.rows, d.width = nil, m.width
	inner := m.width - len(sideMargin)
	for i, line := range d.lines {
		if i == topLine {
			d.top = len(d.rows)
		}
		spaced := spacedText(line)
		spaced.marks = nil
		pieces := exactRows(spaced.text, inner, inner)
		start := 0
		for n, piece := range pieces {
			marks := spaced.rowMarks(start, piece, n > 0, n < len(pieces)-1)
			start += len(piece)
			parts := markedSpans(piece, marks, m.th.plain, m.th.muted)
			lead := span{sideMargin, m.th.plain}
			if n > 0 {
				lead = span{glyphWrap + " ", m.th.muted}
			}
			d.rows = append(d.rows, detailRow{line: i, text: spans(append([]span{lead}, parts...)...)})
		}
	}
}

func (m *model) detailLines() []string {
	m.layOutDetail()
	d := m.detail
	rows := m.detailRows()
	d.top = min(d.top, max(len(d.rows)-rows, 0))
	end := min(d.top+rows, len(d.rows))
	th := m.th
	at := fmt.Sprintf("lines %d-%d of %d", d.rows[d.top].line+1, d.rows[end-1].line+1, len(d.lines))
	title := fit(d.title, max(m.width-cellWidth(separator+at), 1))
	lines := []string{fit(spans(span{title, th.strong}, span{separator + at, th.muted}), m.width)}
	for _, row := range d.rows[d.top:end] {
		lines = append(lines, row.text)
	}
	return append(lines, sideMargin+th.muted.Render(firstFitting(detailKeys, m.width-len(sideMargin))))
}

func (m *model) closeDetail() tea.Cmd {
	if m.detail == nil {
		return nil
	}
	m.detail = nil
	m.resizeGen++
	return m.reprint(m.resizeGen)
}
