package tui

import (
	"fmt"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (m *model) commitNotesResult(o agentdomain.Outcome, chars int) {
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.commitInfo([]span{{glyphResult + " ", m.th.muted}, {fmt.Sprintf("saved the session notes (%s)", agentdomain.CountOf(chars, "character", "characters")), m.th.muted}})
		return
	}
	reason := m.sanitize(strings.TrimRight(o.Reason(), "\n"))
	m.commitWrapped(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "couldn't save the session notes: "+reason, m.th.danger)
}

func (m *model) notesCommand(args []string) {
	if len(args) > 0 {
		m.commitUsage("usage: /notes, with no arguments")
		return
	}
	if m.session.Notes == nil {
		m.commitInfo([]span{{"no notes in this session", m.th.muted}})
		return
	}
	text, err := m.session.Notes()
	if err != nil {
		m.commitError("couldn't read the session notes: " + m.sanitize(err.Error()))
		return
	}
	if strings.TrimSpace(text) == "" {
		m.commitInfo([]span{{"no notes yet: the model writes them with the notes tool as the work goes on", m.th.muted}})
		return
	}
	m.commitInfo([]span{{"the session notes the model keeps, sent again after each compaction:", m.th.muted}})
	m.commitAssistant(m.prose(text), "", 0)
}
