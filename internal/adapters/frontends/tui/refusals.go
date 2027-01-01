package tui

import (
	"fmt"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	refusedInRow = 3
	refusedTitle = "Refused calls, which the model can put right by itself"
)

type refusedCalls struct {
	held  map[string]permission.Action
	texts []string
	inRow int
}

func (m *model) hidesRefusal(callID string, o agentdomain.Outcome) bool {
	action, held := m.refused.held[callID]
	delete(m.refused.held, callID)
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.refused.inRow = 0
	}
	if !o.Correctable || m.cfg.Verbosity != VerbosityMinimal {
		if held {
			m.onRefused(callID, action)
		}
		return false
	}
	if !held {
		action = m.callLines[callID]
		delete(m.callLines, callID)
		delete(m.notesCalls, callID)
	}
	said := strings.TrimRight(o.Reason(), "\n")
	if name := m.callLabel(action); !strings.HasPrefix(said, name+" ") {
		said = name + ": " + said
	}
	m.refused.texts = append(m.refused.texts, said)
	m.refused.inRow++
	if m.refused.inRow == refusedInRow {
		m.refused.inRow = 0
		first, _, _ := strings.Cut(m.sanitize(said), "\n")
		m.commitWarning(fmt.Sprintf("%d calls in a row were refused, the last: %s; %s shows each", refusedInRow, first, m.keyOf(screen.OpenOutput)))
	}
	return true
}

func (m *model) withRefused() *lastOutput {
	if len(m.refused.texts) == 0 {
		return m.last
	}
	refused := strings.Join(m.refused.texts, "\n")
	if m.last == nil {
		return &lastOutput{title: refusedTitle, content: refused}
	}
	return &lastOutput{title: m.last.title, content: strings.TrimRight(m.last.content, "\n") + "\n\n" + refusedTitle + ":\n" + refused}
}
