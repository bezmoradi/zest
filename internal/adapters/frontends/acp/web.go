package acp

import agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"

func (s *sess) webUpdate(ev agentdomain.Event) toolCallUpdate {
	call := ev.Web
	reveal := s.a.cfg.Sanitizer.Reveal
	u := toolCallUpdate{SessionUpdate: "tool_call_update", ToolCallID: reveal(call.ID), Name: "web_" + call.Kind.String(), Status: statusCompleted}
	u.Title = agentdomain.WebLine(call, reveal)
	if outcome := agentdomain.WebOutcome(call); outcome != "" {
		u.Title += " · " + s.a.cfg.Sanitizer.Sanitize(outcome)
	}
	input := "url"
	u.Kind = "fetch"
	if agentdomain.IsWebSearch(call) {
		u.Kind, input = "search", "query"
	}
	if call.Target != "" {
		u.RawInput = map[string]string{input: reveal(call.Target)}
	}
	if call.Error != "" {
		u.Status = statusFailed
		u.RawOutput = map[string]string{"error": s.a.cfg.Sanitizer.Sanitize(call.Error)}
	}
	return u
}
