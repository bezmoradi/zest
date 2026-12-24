package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m *model) fits(text string) bool {
	return m.input.LineCount()+strings.Count(text, "\n") <= inputMaxLines
}

func (m *model) insertChip(text string, taken func(string) bool) string {
	label := freePasteLabel(text, taken)
	m.pastes = append(m.pastes, pastedText{label: label, text: text})
	m.input.InsertString(label)
	return label
}

func (m *model) growSpill(text string) bool {
	chip := slices.IndexFunc(m.pastes, func(p pastedText) bool { return m.spill != "" && p.label == m.spill })
	if chip < 0 {
		return false
	}
	line, at := m.inputLine()
	label := []rune(m.spill)
	if at < len(label) || !slices.Equal(line[at-len(label):at], label) {
		return false
	}
	grown := m.pastes[chip].text + text
	m.deleteRunes(at-len(label), len(label))
	m.pastes = slices.Delete(m.pastes, chip, chip+1)
	m.spill = m.insertChip(grown, m.chipTaken)
	return true
}

func (m *model) takePasteHead() string {
	head := m.pasteHead
	m.pasteHead = ""
	shown := []rune(inputForm.Replace(head))
	line, at := m.inputLine()
	if at < len(shown) || !slices.Equal(line[at-len(shown):at], shown) {
		return ""
	}
	m.deleteRunes(at-len(shown), len(shown))
	return head
}

func cutLines(text string, limit int) (string, string) {
	at := 0
	for range limit {
		next := strings.IndexByte(text[at:], '\n')
		if next < 0 {
			return text, ""
		}
		at += next + 1
	}
	return text[:at-1], text[at-1:]
}

func (m *model) insertRest(rest string) {
	taken := func(label string) bool { return m.chipTaken(label) || strings.Contains(rest, label) }
	for left := rest; left != ""; {
		text, image := m.textBeforeImage(left)
		left = left[len(text)+len(image):]
		if strings.Contains(text, "\n") {
			m.insertChip(m.expandPastes(text), taken)
		} else {
			m.input.InsertString(inputForm.Replace(text))
		}
		m.input.InsertString(image)
	}
}

func (m *model) textBeforeImage(text string) (string, string) {
	first, image := len(text), ""
	for _, p := range m.pastes {
		if at := strings.Index(text, p.label); p.image != nil && at >= 0 && at < first {
			first, image = at, p.label
		}
	}
	return text[:first], image
}

func (m *model) updateInput(msg tea.Msg) tea.Cmd {
	rows := m.input.MaxHeight
	m.input.MaxHeight, m.input.DynamicHeight = 0, false
	input, cmd := m.input.Update(msg)
	input.MaxHeight, input.DynamicHeight = rows, true
	input.SetWidth(m.width)
	if !input.HasSelection() {
		input.ClearSelection()
	}
	m.input = input
	return cmd
}
