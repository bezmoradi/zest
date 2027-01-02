package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	SymbolWidthProbe = 0
	SymbolWidthOne   = 1
	SymbolWidthTwo   = 2

	symbolProbe     = "§"
	symbolProbeWait = 300 * time.Millisecond
	clearProbe      = "\r\x1b[K"

	oneCellSpaceMark = "␣"
	oneCellTabMark   = "⇥"
)

type symbolProbeTimeout struct{}

type probeClearedMsg struct{ wide bool }

var plainSymbols = []string{
	"─", "-", "┃", "|", "•", "*", "·", "-", "…", ".",
	"◇", "o", "◎", "@", "→", ">", "›", ">",
	"↑", "^", "↓", "v", "⊙", "O", "±", "~", "▏", "|", "×", "x",
	"◆", "*", "│", "|", "┼", "+",
}

var toPlain = strings.NewReplacer(plainSymbols...)

func (m *model) probeSymbols() tea.Cmd {
	switch m.cfg.SymbolWidth {
	case SymbolWidthOne, SymbolWidthTwo:
		m.symbolsAreWide(m.cfg.SymbolWidth == SymbolWidthTwo)
		return nil
	}
	return tea.Sequence(
		tea.Raw("\r"+symbolProbe),
		tea.Batch(tea.RequestCursorPosition, tea.Tick(symbolProbeWait, func(time.Time) tea.Msg { return symbolProbeTimeout{} })),
	)
}

func (m *model) onSymbolProbe(pos *tea.CursorPositionMsg) tea.Cmd {
	if m.symbolsMeasured {
		return nil
	}
	m.symbolsMeasured = true
	wide := pos != nil && pos.X >= SymbolWidthTwo
	return tea.Sequence(tea.Raw(clearProbe), func() tea.Msg { return probeClearedMsg{wide: wide} })
}

func (m *model) symbolsAreWide(wide bool) {
	m.haveSymbols = true
	if wide != m.wideSymbols {
		m.wideSymbols = wide
		m.restyle()
	}
}

func (m *model) escapeSymbols(text string) string {
	if !m.wideSymbols {
		return text
	}
	var b strings.Builder
	for _, r := range text {
		if m.ambiguousAtPrompt(r) {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (m *model) ambiguousAtPrompt(r rune) bool {
	if r <= unicode.MaxASCII {
		return false
	}
	symbol := string(r)
	return toPlain.Replace(symbol) != symbol || symbol == oneCellSpaceMark || symbol == oneCellTabMark
}

func (m *model) oneCellMarks(marks []spaceMark) {
	if !m.wideSymbols {
		return
	}
	for i := range marks {
		switch marks[i].glyph {
		case permission.SpaceMark:
			marks[i].glyph = oneCellSpaceMark
		case permission.TabMark:
			marks[i].glyph = oneCellTabMark
		}
	}
}

func (m *model) plain(text string) string {
	text = withoutSaidMarks(text)
	if !m.wideSymbols {
		return text
	}
	return toPlain.Replace(text)
}
