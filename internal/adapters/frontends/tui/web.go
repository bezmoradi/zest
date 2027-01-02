package tui

import (
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (m *model) commitWeb(ev agentdomain.Event) {
	m.commitCall(m.webCall(ev.Web))
}

func (m *model) webCall(call conversation.WebCall) (mark callMark, text string, how kind) {
	call.Target, call.Error = m.cfg.HideKeys(call.Target), m.cfg.HideKeys(call.Error)
	text = agentdomain.WebLine(call, m.reveal)
	if outcome := agentdomain.WebOutcome(call); outcome != "" {
		text += separator + m.sanitize(outcome)
	}
	how = asCommand
	if call.Error != "" {
		how = asError
	}
	return webFetched, text, how
}
