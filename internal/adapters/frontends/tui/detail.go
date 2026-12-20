package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	detailKeys      = "↑↓ PgUp PgDn Home End to scroll · Esc or Ctrl+O to close"
	detailEmpty     = "no tool output yet in this session"
	detailChrome    = 2
	lastOutputTitle = "Last tool output"
)

type detailView struct {
	title string
	lines []string
	top   int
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
	if m.last == nil {
		return m.setHint(detailEmpty, true)
	}
	text := expandTabs(m.sanitize(m.last.content))
	m.detail = &detailView{title: m.reveal(m.last.title), lines: strings.Split(text, "\n")}
	return nil
}

func (m *model) detailRows() int {
	return max(m.frameRows()-detailChrome, 1)
}

func (m *model) detailKey(stroke string) tea.Cmd {
	d := m.detail
	rows := m.detailRows()
	last := max(len(d.lines)-rows, 0)
	switch stroke {
	case "esc", "ctrl+o":
		return m.closeDetail()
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

func (m *model) detailLines() []string {
	d := m.detail
	rows := m.detailRows()
	d.top = min(d.top, max(len(d.lines)-rows, 0))
	end := min(d.top+rows, len(d.lines))
	th := m.th
	lines := []string{fit(spans(span{d.title, th.strong}, span{separator + fmt.Sprintf("lines %d-%d of %d", d.top+1, end, len(d.lines)), th.muted}), m.width)}
	for _, line := range d.lines[d.top:end] {
		lines = append(lines, fit(line, m.width))
	}
	return append(lines, th.muted.Render(fit(detailKeys, m.width)))
}

func (m *model) closeDetail() tea.Cmd {
	if m.detail == nil {
		return nil
	}
	m.detail = nil
	m.resizeGen++
	return m.reprint(m.resizeGen)
}
