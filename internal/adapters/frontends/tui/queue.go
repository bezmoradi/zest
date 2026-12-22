package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	queueCommandName = "/queue"
	queueUsage       = "usage: /queue <message>"
	inputBlanks      = " \t\n" + tabHead + tabRest
)

func queueMessage(text string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(text, inputBlanks), queueCommandName)
	if !ok || (rest != "" && strings.TrimLeft(rest, inputBlanks) == rest) {
		return text, false
	}
	return strings.TrimLeft(rest, inputBlanks), true
}

func (m *model) showQueueUsage() tea.Cmd {
	m.input.Reset()
	m.remember(queueCommandName)
	return m.slash(queueCommandName, queueCommandName)
}
