package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (a *pendingApproval) isMCP() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.Kind == permission.ActionMCP
}

func (a *pendingApproval) isExtension() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.Kind == permission.ActionExtension
}

func (a *pendingApproval) isTool() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.AllowsWholeTool()
}

func (m *model) addExtensionCall(add func(span, string, lipgloss.Style), action permission.Action) {
	m.addCall(add, mcpCall, m.reveal(action.Tool))
	if doors := action.Extension.DoorsInQuestion(); doors != "" {
		add(span{"doors ", m.th.muted}, m.reveal(doors), m.th.plain)
	}
	for line := range strings.SplitSeq(m.revealExact(action.Extension.Input), "\n") {
		add(span{"  ", m.th.plain}, permission.MarkTabs(line), m.th.plain)
	}
}

func (m *model) commitMCPCall(callID string, call permission.MCPCall) {
	m.mcpCalls[callID] = call
	m.commitExact(func(add addLine) { m.addMCPCall(add, call) })
}

func (m *model) addMCPCall(add func(span, string, lipgloss.Style), call permission.MCPCall) {
	m.addCall(add, mcpCall, m.reveal(call.Server)+separator+m.reveal(call.Tool))
	for line := range strings.SplitSeq(m.revealExact(call.Arguments), "\n") {
		add(span{"  ", m.th.plain}, permission.MarkTabs(line), m.th.plain)
	}
}

func (m *model) takeMCPResult(callID string, o agentdomain.Outcome) bool {
	if _, ok := m.mcpCalls[callID]; !ok {
		return false
	}
	delete(m.mcpCalls, callID)
	if o.Status != agentdomain.StatusCompleted {
		m.commitResult(o)
		return true
	}
	if o.IsError {
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		m.commitOutcome("the tool reported an error: "+reason, asError)
		return true
	}
	own, lines := o.OwnContent(), 0
	if own != "" {
		lines = strings.Count(strings.TrimSuffix(own, "\n"), "\n") + 1
	}
	text := "completed" + separator + lineCount(printedLines(o, lines))
	if o.Truncated {
		text += ", output truncated"
	}
	m.commitOutcome(text, asDone)
	return true
}
