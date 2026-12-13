package tui

import (
	"strconv"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const hiddenMask = "********"

type lineField struct {
	value  []rune
	hidden bool
	limit  int
}

func (f *lineField) set(text string) {
	f.value = nil
	f.insert(text)
}

func (f *lineField) text() string {
	return string(f.value)
}

func (f *lineField) insert(text string) {
	for _, r := range text {
		if !unicode.IsPrint(r) || len(f.value) >= f.limit {
			continue
		}
		f.value = append(f.value, r)
	}
}

func (f *lineField) key(k tea.KeyPressMsg) {
	switch k.Keystroke() {
	case "backspace", "ctrl+h":
		if len(f.value) > 0 {
			f.value = f.value[:len(f.value)-1]
		}
	case "ctrl+u":
		f.value = nil
	default:
		f.insert(k.Text)
	}
}

func (f *lineField) view(width int, cursor lipgloss.Style) string {
	if f.hidden {
		return hiddenView(len(f.value)) + cursor.Render(" ")
	}
	shown := f.value
	for room := max(width-1, 1); len(shown) > 0 && ansi.StringWidth(string(shown)) > room; {
		shown = shown[1:]
	}
	return string(shown) + cursor.Render(" ")
}

func hiddenView(count int) string {
	switch count {
	case 0:
		return ""
	case 1:
		return hiddenMask + " 1 character"
	default:
		return hiddenMask + " " + strconv.Itoa(count) + " characters"
	}
}
