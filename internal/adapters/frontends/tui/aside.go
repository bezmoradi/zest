package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

const (
	hintFinishCommand = "send or clear this command first, or press Esc to go back to what you were typing"
)

type inputState struct {
	value         string
	line, column  int
	pastes        []pastedText
	histPos       int
	recalled      string
	recalledPaths []string
	recalledNamed []pastedText
	loaded        *loadedPrompt
	menuClosed    string
	filesClosed   string
	wordsClosed   string
}

func (m *model) inputNow() inputState {
	return inputState{
		value: m.input.Value(), line: m.input.Line(), column: m.input.Column(), pastes: m.pastes,
		histPos: m.histPos, recalled: m.recalled, recalledPaths: m.recalledPaths, recalledNamed: m.recalledNamed,
		loaded: m.loaded, menuClosed: m.menuClosed, filesClosed: m.at.closed, wordsClosed: m.words.closed,
	}
}

func (m *model) showInput(s inputState) {
	m.input.SetValue(s.value)
	m.input.MoveToEnd()
	for m.input.Line() > s.line {
		m.input.CursorUp()
	}
	m.input.SetCursorColumn(s.column)
	m.pastes = s.pastes
	m.histPos = min(s.histPos, len(m.history))
	m.recalled, m.recalledPaths, m.recalledNamed = s.recalled, s.recalledPaths, s.recalledNamed
	m.loaded = s.loaded
	m.menuClosed, m.at.closed, m.words.closed = s.menuClosed, s.filesClosed, s.wordsClosed
}

func (m *model) isShortcut(k tea.KeyPressMsg) bool {
	shortcut := m.cfg.Display.CommandsKey
	return shortcut != "" && m.typing() && strokeOf(k) == shortcut
}

func (m *model) partOfPaste() bool {
	return m.arrived.Sub(m.burst.at) < burstGap || m.arrived.Sub(m.pasted) < keyGuard
}

func (m *model) openCommands() tea.Cmd {
	if !m.ready || m.opening != nil || m.partOfPaste() || len(m.menuItems()) > 0 {
		return nil
	}
	if m.aside != nil {
		return m.setHint(hintFinishCommand, true)
	}
	if m.hintUntilTyped {
		m.clearHint()
	}
	m.setDraftAside()
	m.setInput("/")
	m.menuClosed = ""
	return nil
}

func (m *model) setDraftAside() {
	before := m.inputNow()
	m.aside = &before
	m.emptyInput()
}

func (m *model) freeInput() {
	if m.aside == nil && m.input.Value() != "" {
		m.setDraftAside()
		return
	}
	m.putDraftAway()
	m.emptyInput()
}

func (m *model) keepsDraft() bool {
	return m.aside != nil && m.aside.value != ""
}

func (m *model) asideDrafts() []draft {
	if m.aside == nil {
		return nil
	}
	return m.draftsOf(*m.aside)
}

func (m *model) bringBackAside() {
	if m.aside != nil && m.approval == nil && m.input.Value() == "" && len(m.typed) == 0 {
		m.leaveCommand()
	}
}

func (m *model) leaveCommand() bool {
	if m.aside == nil {
		return false
	}
	var unfinished []draft
	if text := strings.TrimSpace(m.typedText()); text != "" && (strings.ContainsFunc(text, unicode.IsSpace) || !commandLine(text)) {
		unfinished = m.inputDrafts()
	}
	m.showInput(*m.aside)
	m.aside = nil
	m.drafts = append(m.drafts, unfinished...)
	return len(unfinished) > 0
}

func (m *model) escape() tea.Cmd {
	if m.leaveCommand() {
		return m.setHint(hintUnsentWaits, false)
	}
	return nil
}
