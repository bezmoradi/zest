package tui

import (
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

func (m *model) promptLines(text string) []string {
	row := m.look.pattern(screen.Prompt, screen.Words)
	return row.around(wrapLines(text, m.width-row.taken()), row.words)
}

func (m *model) commitPrompt(text string) {
	m.commitLines(func() []string { return append([]string{""}, m.promptLines(text)...) })
}

func (m *model) pastPromptLines(text string) []string {
	row := m.look.pattern(screen.PastPrompt, screen.Words)
	return row.around(m.resumedLines(wrapLines(text, m.width-row.taken()), ellipsis), row.words)
}

func (m *model) commitPromptNote(text string) {
	m.commitLines(func() []string {
		row := m.look.pattern(screen.PromptNote, screen.Words)
		return row.around(wrapSpans([]span{{text, row.words}}, m.width-row.taken()), m.th.plain)
	})
}
