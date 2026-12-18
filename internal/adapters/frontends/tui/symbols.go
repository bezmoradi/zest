package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	SymbolWidthProbe = 0
	SymbolWidthOne   = 1
	SymbolWidthTwo   = 2

	symbolProbe     = "§"
	symbolProbeWait = 300 * time.Millisecond
	clearProbe      = "\r\x1b[K"
)

type symbolProbeTimeout struct{}

var plainSymbols = strings.NewReplacer(
	"─", "-", "┃", "|", "│", "|", "•", "*", "·", "-", "…", ".",
	"◆", "*", "◇", "o", "◎", "@", "→", ">", "›", ">",
)

func (m *model) probeSymbols() tea.Cmd {
	switch m.cfg.SymbolWidth {
	case SymbolWidthOne, SymbolWidthTwo:
		m.wideSymbols = m.cfg.SymbolWidth == SymbolWidthTwo
		m.haveSymbols = true
		return nil
	}
	return tea.Batch(
		tea.Sequence(tea.Raw("\r"+symbolProbe), tea.RequestCursorPosition),
		tea.Tick(symbolProbeWait, func(time.Time) tea.Msg { return symbolProbeTimeout{} }),
	)
}

func (m *model) onSymbolProbe(pos *tea.CursorPositionMsg) tea.Cmd {
	if m.haveSymbols {
		return nil
	}
	m.haveSymbols = true
	m.wideSymbols = pos != nil && pos.X >= SymbolWidthTwo
	return tea.Batch(tea.Raw(clearProbe), m.checkReady())
}

func (m *model) plain(text string) string {
	if !m.wideSymbols {
		return text
	}
	return plainSymbols.Replace(text)
}
