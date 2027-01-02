package tui

import (
	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

var editorPresses = map[screen.KeyAction]tea.KeyPressMsg{
	screen.DeleteToLineEnd:   {Code: 'k', Mod: tea.ModCtrl},
	screen.DeleteToLineStart: {Code: 'u', Mod: tea.ModCtrl},
	screen.DeleteWord:        {Code: 'w', Mod: tea.ModCtrl},
	screen.NewLine:           {Code: 'j', Mod: tea.ModCtrl},
}

func (m *model) keyPlace() screen.Place {
	switch {
	case m.approval != nil:
		return screen.AtApproval
	case m.panel != nil:
		return screen.InPanel
	case m.detail != nil:
		return screen.OverOutput
	}
	return screen.AtInput
}

func (m *model) keysHere() screen.Shortcuts {
	return m.cfg.Display.Keys.In(m.keyPlace())
}

func (m *model) actionOf(k tea.KeyPressMsg) screen.KeyAction {
	return m.keysHere().Action(strokeOf(k))
}

func (m *model) keyOf(action screen.KeyAction) string {
	return m.cfg.Display.Keys.Shown(action)
}

func (m *model) editorKey(k tea.KeyPressMsg) (tea.KeyPressMsg, bool) {
	keys, stroke := m.keysHere(), strokeOf(k)
	action := keys.Action(stroke)
	if press, edits := editorPresses[action]; edits {
		return press, true
	}
	return k, keys.LeavesToEditor(stroke)
}
