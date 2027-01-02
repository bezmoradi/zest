package tui

import (
	"fmt"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (m *model) commitNotesResult(o agentdomain.Outcome, chars int) {
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.commitOutcome(fmt.Sprintf("saved the session notes (%s)", agentdomain.CountOf(chars, "character", "characters")), asDone|fixedColors)
		return
	}
	reason := m.sanitize(strings.TrimRight(o.Reason(), "\n"))
	m.commitOutcome("couldn't save the session notes: "+reason, asError)
}

func (m *model) notesCommand(args []string) {
	if len(args) > 0 {
		m.commitError("usage: `/notes`, with no arguments")
		return
	}
	if m.session.Notes == nil {
		m.commitNote("no notes in this session", asDetail)
		return
	}
	text, err := m.session.Notes()
	if err != nil {
		m.commitError("couldn't read the session notes: " + m.errorText(err))
		return
	}
	if strings.TrimSpace(text) == "" {
		m.commitNote("no notes yet: the model writes them with the notes tool as the work goes on", asDetail)
		return
	}
	m.commitNote("the session notes the model keeps, sent again after each compaction:", asDetail)
	m.commitAssistant(m.prose(text), "", 0)
}
