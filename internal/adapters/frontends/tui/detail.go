package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	detailEmpty     = "no tool output yet in this session"
	detailChrome    = 2
	leastCutTitle   = 12
	leastTitleStart = 4
	lastOutputTitle = "Last tool output"
)

func (d *detailView) hints(closes string) []string {
	keysCloseView := "Esc or " + closes + " to close"
	if len(d.entries) == 0 {
		return []string{keysAllScroll + separator + keysCloseView, keysScroll + separator + keysClose, keysClose}
	}
	return []string{
		keysAllMove + separator + keysToInput + separator + keysCloseView,
		keysMove + separator + keysToInput + separator + keysClose,
		keysToInput + separator + keysClose,
		keysMove + separator + keysClose,
		keysClose,
	}
}

type detailView struct {
	title   string
	detail  string
	count   int
	draw    func(pick int) ([]detailRow, []stretch)
	rows    []detailRow
	entries []stretch
	width   int
	now     func(*detailView) bool
	follow  bool
	pick    int
	top     int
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
	return lastOutputTitle
}

func (m *model) openDetail() tea.Cmd {
	last := m.withRefused()
	if last == nil {
		return m.setHint(detailEmpty, true)
	}
	lines := strings.Split(m.sanitize(last.content), "\n")
	m.detail = &detailView{
		title: m.revealLine(last.title),
		count: len(lines),
		draw:  func(int) ([]detailRow, []stretch) { return m.outputRows(lines), nil },
	}
	return nil
}

func (m *model) detailRows() int {
	return max(m.frameRows()-detailChrome, 1)
}

func (m *model) detailKey(stroke string, action screen.KeyAction) tea.Cmd {
	if action == screen.OpenOutput {
		return m.closeDetail()
	}
	d := m.detail
	rows := m.detailRows()
	m.layOutDetail()
	switch stroke {
	case "esc":
		return m.closeDetail()
	case "ctrl+c":
		closed := m.closeDetail()
		if m.run == nil && m.input.Value() != "" {
			return closed
		}
		return tea.Batch(closed, m.interrupt())
	}
	if len(d.entries) == 0 {
		last := max(len(d.rows)-rows, 0)
		d.top, _ = scrolled(stroke, d.top, rows, last)
		d.follow = d.now != nil && d.top == last
		return nil
	}
	if stroke == "enter" {
		return m.enterRow(d.entries[d.pick])
	}
	d.pick, d.top = stepped(stroke, d.entries, d.pick, d.top, rows)
	d.rows, d.entries = d.draw(d.pick)
	return nil
}

func (m *model) enterRow(picked stretch) tea.Cmd {
	if d := m.detail; !picked.onScreen(d.top, m.detailRows()) {
		d.top = picked.row
		return nil
	}
	closed := m.closeDetail()
	return tea.Batch(closed, picked.enter())
}

func (m *model) layOutDetail() {
	d := m.detail
	grown := d.now != nil && d.now(d)
	if grown || d.width != m.width {
		topLine := 0
		if d.top < len(d.rows) {
			topLine = d.rows[d.top].line
		}
		d.rows, d.entries = d.draw(d.pick)
		d.width = m.width
		d.top = max(slices.IndexFunc(d.rows, func(row detailRow) bool { return row.line == topLine }), 0)
	}
	rows := m.detailRows()
	if d.follow {
		d.top = len(d.rows)
	}
	if len(d.entries) > 0 {
		d.top = d.entries[d.pick].shown(d.top, rows)
	}
	d.top = min(max(d.top, 0), max(len(d.rows)-rows, 0))
}

func (m *model) outputRows(lines []string) []detailRow {
	var rows []detailRow
	inner := m.width - len(sideMargin)
	for i, line := range lines {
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
			rows = append(rows, detailRow{line: i, text: spans(append([]span{lead}, parts...)...)})
		}
	}
	return rows
}

func (m *model) detailLines() []string {
	m.layOutDetail()
	d := m.detail
	rows := m.detailRows()
	end := min(d.top+rows, len(d.rows))
	th := m.th
	if len(d.rows) < rows {
		lines := append([]string{""}, titleLines(th, m.width, d.title, d.detail)...)
		for _, row := range d.rows {
			lines = append(lines, row.text)
		}
		if len(d.rows)+1 < rows {
			lines = append(lines, "")
		}
		return append(lines, m.detailFoot())
	}
	lines := titleLines(th, m.width, "", d.linesShown(end, m.width-len(sideMargin)))
	if d.title != "" {
		title, at := d.titleAndLines(end, m.width-len(sideMargin))
		lines = titleLines(th, m.width, title, at)
	}
	for _, row := range d.rows[d.top:end] {
		lines = append(lines, row.text)
	}
	return append(lines, m.detailFoot())
}

func (d *detailView) linesShown(end, room int) string {
	from := fmt.Sprintf("lines %d-%d", d.rows[d.top].line+1, d.rows[end-1].line+1)
	all := from + fmt.Sprintf(" of %d", d.count)
	if d.detail == "" {
		return firstFitting([]string{all, from}, room)
	}
	return firstFitting([]string{d.detail + separator + all, all, from}, room)
}

func (d *detailView) titleAndLines(end, alone int) (title, at string) {
	at = d.linesShown(end, alone)
	room := alone - cellWidth(separator+at)
	if wide := cellWidth(d.title); wide > room && (room < leastTitleStart || room < leastCutTitle && wide <= alone) {
		return fit(d.title, alone), ""
	}
	return fit(d.title, room), at
}

func (m *model) detailFoot() string {
	return sideMargin + m.th.muted.Render(firstFitting(m.detail.hints(m.keyOf(screen.OpenOutput)), m.width-len(sideMargin)))
}

func (m *model) closeDetail() tea.Cmd {
	if m.detail == nil {
		return nil
	}
	m.detail = nil
	m.resizeGen++
	return m.reprint(m.resizeGen)
}
