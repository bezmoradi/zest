package tui

import (
	"strings"
	"unicode"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	queueCommandName = "/queue"
	inputBlanks      = " \t\n"
)

func queueMessage(text string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeftFunc(text, unicode.IsSpace), queueCommandName)
	message := strings.TrimLeftFunc(rest, unicode.IsSpace)
	if !ok || (rest != "" && message == rest) {
		return text, false
	}
	return message, true
}

func (m *model) asMessage(text string) string {
	trimmed := strings.TrimSpace(text)
	_, own := agentdomain.ParseOwnCommand(trimmed)
	if trimmed == "" || !own && !commandLine(trimmed) || m.skillCommand(trimmed) {
		return text
	}
	return queueCommandName + " " + text
}
