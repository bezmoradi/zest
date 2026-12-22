package tui

import (
	"slices"
	"strconv"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const hiddenMask = "********"

type lineField struct {
	value  []rune
	at     int
	hidden bool
	limit  int
}

func (f *lineField) set(text string) {
	f.value, f.at = nil, 0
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
		f.value = slices.Insert(f.value, f.at, r)
		f.at++
	}
}

func (f *lineField) key(k tea.KeyPressMsg) {
	switch k.Keystroke() {
	case "backspace", "ctrl+h":
		f.cutTo(max(f.at-1, 0))
	case "delete":
		if f.at < len(f.value) {
			f.value = slices.Delete(f.value, f.at, f.at+1)
		}
	case "ctrl+u":
		f.cutTo(0)
	case "ctrl+w":
		f.cutTo(f.wordStart())
	case "left":
		f.move(-1)
	case "right":
		f.move(1)
	case "home":
		f.jump(0)
	case "end":
		f.jump(len(f.value))
	default:
		f.insert(k.Text)
	}
}

func (f *lineField) cutTo(start int) {
	f.value = slices.Delete(f.value, start, f.at)
	f.at = start
}

func (f *lineField) wordStart() int {
	i := f.at
	for i > 0 && unicode.IsSpace(f.value[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(f.value[i-1]) {
		i--
	}
	return i
}

func (f *lineField) jump(to int) {
	if !f.hidden {
		f.at = to
	}
}

func (f *lineField) move(step int) {
	to := f.at + step
	for to > 0 && to < len(f.value) && cellWidth(string(f.value[to])) == 0 {
		to += step
	}
	f.jump(min(max(to, 0), len(f.value)))
}

func (f *lineField) view(width int, cursor lipgloss.Style) string {
	if f.hidden {
		return hiddenView(len(f.value)) + cursor.Render(" ")
	}
	under, after := " ", ""
	if f.at < len(f.value) {
		next := f.at + 1
		for next < len(f.value) && cellWidth(string(f.value[next])) == 0 {
			next++
		}
		under, after = string(f.value[f.at:next]), string(f.value[next:])
	}
	before := f.value[:f.at]
	for room := max(width-cellWidth(under), 1); len(before) > 0 && cellWidth(string(before)) > room; {
		before = before[1:]
	}
	room := max(width-cellWidth(string(before))-cellWidth(under), 0)
	return string(before) + cursor.Render(under) + ansi.Truncate(after, room, "")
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
