package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	queueCommandName = "/queue"
	queueUsage       = "usage: /queue <message>"
	inputBlanks      = " \t\n"
)

func queueMessage(text string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(text, inputBlanks), queueCommandName)
	if !ok || (rest != "" && !strings.ContainsAny(rest[:1], inputBlanks)) {
		return text, false
	}
	return strings.TrimLeft(rest, inputBlanks), true
}

func (m *model) showQueueUsage() tea.Cmd {
	if m.run != nil {
		return m.setHint(queueUsage, true)
	}
	m.input.Reset()
	m.remember(queueCommandName)
	return m.slash(queueCommandName, queueCommandName)
}
