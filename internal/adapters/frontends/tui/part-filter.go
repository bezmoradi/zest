package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type choiceFilter struct {
	field lineField
	every []settingChoice
}

func filterOf(every []settingChoice) *choiceFilter {
	return &choiceFilter{field: lineField{words: true, limit: filterMax}, every: every}
}

func (f *choiceFilter) typed() bool {
	return f != nil && strings.TrimSpace(f.field.text()) != ""
}

func (f *choiceFilter) matching() []settingChoice {
	if !f.typed() {
		return f.every
	}
	words := wordsTyped(f.field.text())
	return slices.DeleteFunc(slices.Clone(f.every), func(c settingChoice) bool { return !holdsWords(c.search, words) })
}

func wordsTyped(text string) []string {
	return strings.Fields(strings.ToLower(text))
}

func holdsWords(search string, words []string) bool {
	return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(search, word) })
}

func (f *choiceFilter) count(shown int) string {
	return conversation.GroupDigits(int64(shown)) + " of " + conversation.GroupDigits(int64(len(f.every)))
}

func (p *settingsPanel) filterKey(k tea.KeyPressMsg) bool {
	stroke := strokeOf(k)
	if _, moves := moved(stroke, p.pick, len(p.choices)); moves {
		p.problem = ""
		return false
	}
	switch stroke {
	case "enter":
		return false
	case "esc", "ctrl+c":
		if !p.find.typed() {
			return false
		}
		p.find.field.set("")
	case "left":
		if !p.find.typed() {
			return false
		}
		p.find.field.key(k)
	default:
		p.find.field.key(k)
	}
	p.narrow()
	return true
}

func (p *settingsPanel) narrow() {
	at := ""
	if p.pick >= 0 && p.pick < len(p.choices) {
		at = p.choices[p.pick].value
	}
	p.choices = p.find.matching()
	p.pick, p.top, p.problem = max(pickOf(p.choices, at), 0), 0, ""
}
