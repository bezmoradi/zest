package tui

import (
	"reflect"
	"sync"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	shortcutKept   = "If nothing happens, the system or your terminal keeps those keys: press others"
	shortcutAsk    = "Press the shortcut you want"
	shortcutChange = "press another to change it · Backspace to remove it"
)

type boundKeys interface {
	Enabled() bool
	Keys() []string
}

var editorKeys = sync.OnceValue(func() []string {
	var keys []string
	for _, field := range reflect.ValueOf(newInput().KeyMap).Fields() {
		if binding, ok := reflect.TypeAssert[boundKeys](field); ok && binding.Enabled() {
			keys = append(keys, binding.Keys()...)
		}
	}
	return keys
})

func CheckKeys(keys screen.Shortcuts, keyOfCommands string) error {
	return keys.Check(keyOfCommands, editorKeys())
}

func (m *model) askShortcut() {
	m.panel.pressing, m.panel.note = true, shortcutKept
}

func (m *model) shortcutHead() string {
	leave := m.panel.leaveKeys()
	if saved := m.panel.values[screen.KeyOfCommands].Value; saved != "" {
		return savedPrefix + screen.ShownKey(saved) + separator + shortcutChange + separator + leave
	}
	return shortcutAsk + separator + leave
}

func (m *model) shortcutPressed(k tea.KeyPressMsg) tea.Cmd {
	p, stroke := m.panel, k.Keystroke()
	switch {
	case stroke == "esc" || stroke == "ctrl+c":
		m.panelDone()
		return nil
	case p.values[screen.KeyOfCommands].Value != "" && (erasesBack(stroke) || stroke == "delete"):
		return m.saveKey(keyDefault)
	}
	if err := m.cfg.Display.Keys.CheckPressedForCommands(stroke, editorKeys()); err != nil {
		p.problem = m.errorText(err)
		return nil
	}
	return m.saveKey(stroke)
}
