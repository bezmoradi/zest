package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	resizeSettle = 200 * time.Millisecond
	eraseScreen  = ansi.EraseEntireScreen + ansi.CursorHomePosition
	clearAll     = ansi.EraseEntireScreen + ansi.EraseEntireDisplay + ansi.CursorHomePosition
)

func (m *model) reprint(gen int) tea.Cmd {
	if gen != m.resizeGen || m.narrowWidth > 0 {
		return nil
	}
	if m.printing || len(m.queue) > 0 {
		return tea.Tick(resizeSettle, func(time.Time) tea.Msg { return resizedMsg{gen: gen} })
	}
	blocks := make([]string, 0, len(m.printed))
	for _, render := range m.printed {
		if b := render(); b != "" {
			blocks = append(blocks, b)
		}
	}
	body := m.plain(strings.Join(blocks, "\n"))
	if m.unstyled {
		body = ansi.Strip(body)
	}
	m.blankAbove = len(blocks) == 0
	m.printing = true
	return tea.Sequence(tea.Println(clearAll+body), tea.ClearScreen, func() tea.Msg { return printedMsg{} })
}
