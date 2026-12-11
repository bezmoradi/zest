package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type drawnFrame struct {
	above []int
}

func newDrawnFrame(lines []string, cursorRow int) drawnFrame {
	f := drawnFrame{above: make([]int, 0, cursorRow)}
	for _, line := range lines[:min(cursorRow, len(lines))] {
		f.above = append(f.above, ansi.StringWidth(strings.TrimRight(ansi.Strip(line), " ")))
	}
	return f
}

func (f drawnFrame) reflowedRows(width int) tea.Cmd {
	if width < 1 {
		return nil
	}
	extra := 0
	for _, w := range f.above {
		if w > width {
			extra += (w - 1) / width
		}
	}
	if extra == 0 {
		return nil
	}
	return tea.Sequence(tea.Raw(ansi.CursorUp(extra)), tea.ClearScreen)
}
