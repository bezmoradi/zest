package domain

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const lastFunctionKey = 63

var errNoShortcut = errors.New(`it isn't a shortcut, such as "ctrl+p", "alt+p" or "f6"`)

type shortcut struct {
	held []string
	key  string
}

func heldKeys() []string {
	return []string{"ctrl", "alt", "shift", "meta", "hyper", "super"}
}

func heldKeyOnMac(name string) string {
	switch name {
	case "cmd":
		return "super"
	case "option":
		return "alt"
	}
	return name
}

func namedKey(key string) string {
	return map[string]string{
		"enter": "Enter", "tab": "Tab", "backspace": "Backspace", "esc": "Esc", "space": "Space",
		"up": "Up", "down": "Down", "left": "Left", "right": "Right",
		"insert": "Insert", "delete": "Delete", "pgup": "Page Up", "pgdown": "Page Down", "home": "Home", "end": "End",
	}[key]
}

func sameInManyTerminals(s shortcut) string {
	switch s.written() {
	case "shift+tab", "alt+enter":
		return ""
	case "ctrl+i":
		return "tab"
	case "ctrl+m":
		return "enter"
	case "ctrl+[", "ctrl+3":
		return "esc"
	case "ctrl+8", "ctrl+?":
		return "backspace"
	}
	if len(s.held) > 0 && slices.Contains([]string{"enter", "tab", "backspace", "esc"}, s.key) {
		return s.key
	}
	return ""
}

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
		name = heldKeyOnMac(name)
		if !joined || after == "" || !slices.Contains(heldKeys(), name) {
			break
		}
		held[name], rest = true, after
	}
	s := shortcut{key: rest}
	for _, name := range heldKeys() {
		if held[name] {
			s.held = append(s.held, name)
		}
	}
	return s, s.functionKey() || namedKey(rest) != "" || s.letter()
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

func (s shortcut) shown() string {
	parts := make([]string, 0, len(s.held)+1)
	for _, name := range s.held {
		if name == "super" && runtime.GOOS == "darwin" {
			name = "cmd"
		}
		parts = append(parts, strings.ToUpper(name[:1])+name[1:])
	}
	key := namedKey(s.key)
	if key == "" {
		key = strings.ToUpper(s.key)
	}
	return strings.Join(append(parts, key), "+")
}

func ShownKey(written string) string {
	s, ok := readShortcut(written)
	if !ok {
		return written
	}
	return s.shown()
}

func checkShortcut(text string, used func(written string) bool) error {
	s, ok := readShortcut(text)
	if !ok {
		return errNoShortcut
	}
	if err := s.refused(used); err != nil {
		return err
	}
	if written := s.written(); written != text {
		return fmt.Errorf("write it as %q", written)
	}
	return nil
}

func (s shortcut) refused(used func(written string) bool) error {
	if used(s.written()) {
		return fmt.Errorf("%s is already used by Zest", s.shown())
	}
	same := sameInManyTerminals(s)
	switch {
	case same != "":
		return fmt.Errorf("many terminals send %s as %s, which is already used by Zest", s.shown(), namedKey(same))
	case s.typesText():
		name := s.shown()
		if len(s.held) == 0 && s.letter() {
			name = strconv.Quote(s.key)
		}
		why := name + " types text: hold Ctrl or Alt with a key, or press a function key"
		if s.key[0] >= utf8.RuneSelf {
			why += "; on a Mac, Option types such letters until the terminal sends it as Alt"
		}
		return errors.New(why)
	case len(s.held) == 0 && !s.functionKey():
		return fmt.Errorf("hold Ctrl or Alt with %s, or press a function key", s.shown())
	}
	return nil
}
