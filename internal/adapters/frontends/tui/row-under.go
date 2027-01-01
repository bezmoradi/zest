package tui

import (
	"maps"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	rowsKeptUnder      = 2
	rowsKeptUnderInLow = 1
)

func (m *model) withRowUnder(rows []string) []string {
	under := m.rowUnder()
	if len(rows)+len(under) < m.frameRows() {
		rows = append(rows, "")
	}
	return append(rows, under...)
}

func (m *model) rowsUnderCount() int {
	kept := rowsKeptUnder
	if m.windowIsLow() {
		kept = rowsKeptUnderInLow
	}
	return max(kept, len(m.rowUnder()))
}

func (m *model) asks() bool {
	return m.approval != nil || m.panel != nil && m.panel.asksTrust()
}

func (m *model) rowUnder() []string {
	room, texts := m.width-len(sideMargin), m.itemTexts()
	texts = maps.Clone(texts)
	maps.DeleteFunc(texts, func(name string, _ screen.ShortText) bool { return m.layout.Hides(name, m.asks()) })
	line := m.place(underScreen, texts)
	free := func() int { return room - line.width(0, len(line.items)) }
	line.giveWay(underScreen.GivesWay, free, room)
	row := line.spans(0, len(line.items), m.th.inGray)
	if free() >= 0 {
		return []string{sideMargin + spans(joined(row, m.th.muted)...)}
	}
	var rows []string
	for _, text := range row {
		if text.text != "" {
			rows = append(rows, sideMargin+spans(text))
		}
	}
	return rows
}
