package tui

import (
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const glyphWeb = "⊙"

func (m *model) commitWeb(ev agentdomain.Event) {
	draw := m.webLines(ev.Web)
	m.commit(func() string { return strings.Join(draw(), "\n") })
}

func (m *model) webLines(call conversation.WebCall) func() []string {
	call.Target, call.Error = m.cfg.HideKeys(call.Target), m.cfg.HideKeys(call.Error)
	text := agentdomain.WebLabel(call) + " " + strings.ReplaceAll(m.reveal(call.Target), "\n", " ")
	failed := call.Error != ""
	if outcome := agentdomain.WebOutcome(call); outcome != "" {
		text += separator + m.sanitize(outcome)
	}
	return func() []string {
		style := m.th.plain
		if failed {
			style = m.th.danger
		}
		lead := span{glyphWeb + " ", m.th.command.Bold(true)}
		return gutter(lead, "  ", wrapLines(text, m.width-2), style)
	}
}
