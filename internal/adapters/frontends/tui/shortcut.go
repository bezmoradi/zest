package tui

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

const (
	commandsKey     = "ui.commands_key"
	shortcutKept    = "If nothing happens, the system or your terminal keeps those keys: press others"
	shortcutAsk     = "Press the shortcut you want"
	shortcutChange  = "press another to change it · Backspace to remove it"
	lastFunctionKey = 63
)

var errNoShortcut = errors.New(`it isn't a shortcut, such as "ctrl+p", "alt+p" or "f6"`)

type boundKeys interface {
	Enabled() bool
	Keys() []string
}

type shortcut struct {
	held []string
	key  string
}

var heldKeys = []string{"ctrl", "alt", "shift", "meta", "hyper", "super"}

var heldKeysOnMac = map[string]string{"cmd": "super", "option": "alt"}

var namedKeys = map[string]string{
	"enter": "Enter", "tab": "Tab", "backspace": "Backspace", "esc": "Esc", "space": "Space",
	"up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"insert": "Insert", "delete": "Delete", "pgup": "Page Up", "pgdown": "Page Down", "home": "Home", "end": "End",
}

var sameInManyTerminals = map[string]string{
	"ctrl+i": "tab", "ctrl+m": "enter", "ctrl+[": "esc", "ctrl+3": "esc", "ctrl+8": "backspace", "ctrl+?": "backspace",
}

var sameHoweverHeld = []string{"enter", "tab", "backspace", "esc"}

var repeatedByArrows = []string{"ctrl+p", "ctrl+n"}

var shortcutsInUse = sync.OnceValue(func() map[string]bool {
	used := map[string]bool{}
	for _, row := range keyHelp("Ctrl+J") {
		for name := range strings.SplitSeq(row[0], ", ") {
			if s, ok := readShortcut(name); ok {
				used[s.written()] = true
			}
		}
	}
	for _, field := range reflect.ValueOf(newInput().KeyMap).Fields() {
		if binding, ok := reflect.TypeAssert[boundKeys](field); ok && binding.Enabled() {
			for _, name := range binding.Keys() {
				used[name] = !slices.Contains(repeatedByArrows, name)
			}
		}
	}
	return used
})

func readShortcut(text string) (shortcut, bool) {
	rest := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return unicode.ToLower(r)
		}
		return r
	}, text)
	held := map[string]bool{}
	for {
		name, after, joined := strings.Cut(rest, "+")
		if other, ok := heldKeysOnMac[name]; ok {
			name = other
		}
		if !joined || after == "" || !slices.Contains(heldKeys, name) {
			break
		}
		held[name], rest = true, after
	}
	s := shortcut{key: rest}
	for _, name := range heldKeys {
		if held[name] {
			s.held = append(s.held, name)
		}
	}
	return s, s.functionKey() || namedKeys[rest] != "" || s.letter()
}

func (s shortcut) letter() bool {
	r, size := utf8.DecodeRuneInString(s.key)
	return size == len(s.key) && r != utf8.RuneError && r != ' ' && unicode.IsPrint(r)
}

func (s shortcut) functionKey() bool {
	number, ok := strings.CutPrefix(s.key, "f")
	n, err := strconv.Atoi(number)
	return ok && err == nil && n >= 1 && n <= lastFunctionKey && number == strconv.Itoa(n)
}

func (s shortcut) typesText() bool {
	return (s.letter() || s.key == "space") && !slices.ContainsFunc(s.held, func(name string) bool { return name != "shift" })
}

func (s shortcut) written() string {
	return strings.Join(append(slices.Clone(s.held), s.key), "+")
}

func (s shortcut) String() string {
	parts := make([]string, 0, len(s.held)+1)
	for _, name := range s.held {
		if name == "super" && runtime.GOOS == "darwin" {
			name = "cmd"
		}
		parts = append(parts, strings.ToUpper(name[:1])+name[1:])
	}
	shown := namedKeys[s.key]
	if shown == "" {
		shown = strings.ToUpper(s.key)
	}
	return strings.Join(append(parts, shown), "+")
}

func shortcutShown(written string) string {
	s, ok := readShortcut(written)
	if !ok {
		return written
	}
	return s.String()
}

func (s shortcut) refused() error {
	if shortcutsInUse()[s.written()] {
		return fmt.Errorf("%s is already used by Zest", s)
	}
	same := sameInManyTerminals[s.written()]
	if len(s.held) > 0 && slices.Contains(sameHoweverHeld, s.key) {
		same = s.key
	}
	switch {
	case same != "":
		return fmt.Errorf("many terminals send %s as %s, which is already used by Zest", s, namedKeys[same])
	case s.typesText():
		name := s.String()
		if len(s.held) == 0 && s.letter() {
			name = strconv.Quote(s.key)
		}
		why := name + " types text: hold Ctrl or Alt with a key, or press a function key"
		if s.key[0] >= utf8.RuneSelf {
			why += "; on a Mac, Option types such letters until the terminal sends it as Alt"
		}
		return errors.New(why)
	case len(s.held) == 0 && !s.functionKey():
		return fmt.Errorf("hold Ctrl or Alt with %s, or press a function key", s)
	}
	return nil
}

func CheckShortcut(text string) error {
	s, ok := readShortcut(text)
	if !ok {
		return errNoShortcut
	}
	if err := s.refused(); err != nil {
		return err
	}
	if written := s.written(); written != text {
		return fmt.Errorf("write it as %q", written)
	}
	return nil
}

func (m *model) askShortcut() {
	m.panel.pressing, m.panel.note = true, shortcutKept
}

func (m *model) shortcutHead() string {
	back := "Esc to go back"
	if m.panel.direct {
		back = "Esc to close"
	}
	if now := m.panel.values[commandsKey].Value; now != "" {
		return "now " + shortcutShown(now) + separator + shortcutChange + separator + back
	}
	return shortcutAsk + separator + back
}

func (m *model) shortcutPressed(k tea.KeyPressMsg) tea.Cmd {
	p, stroke := m.panel, k.Keystroke()
	switch {
	case stroke == "esc" || stroke == "ctrl+c":
		m.panelDone()
		return nil
	case p.values[commandsKey].Value != "" && (erasesBack(stroke) || stroke == "delete"):
		return m.saveKey(keyDefault)
	}
	if err := CheckShortcut(stroke); err != nil {
		p.problem = m.sanitize(err.Error())
		return nil
	}
	return m.saveKey(stroke)
}
