package acp

import agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"

func (s *sess) webUpdate(ev agentdomain.Event) toolCallUpdate {
	call := ev.Web
	reveal := s.a.cfg.Sanitizer.Reveal
	target := reveal(call.Target)
	u := toolCallUpdate{SessionUpdate: "tool_call_update", ToolCallID: reveal(call.ID), Name: "web_" + call.Kind.String(), Status: statusCompleted}
	u.Title = agentdomain.WebLabel(call) + " " + target
	if outcome := agentdomain.WebOutcome(call); outcome != "" {
		u.Title += " · " + s.a.cfg.Sanitizer.Sanitize(outcome)
	}
	if agentdomain.IsWebSearch(call) {
		u.Kind, u.RawInput = "search", map[string]string{"query": target}
	} else {
		u.Kind, u.RawInput = "fetch", map[string]string{"url": target}
	}
	if call.Error != "" {
		u.Status = statusFailed
		u.RawOutput = map[string]string{"error": s.a.cfg.Sanitizer.Sanitize(call.Error)}
	}
	return u
}
