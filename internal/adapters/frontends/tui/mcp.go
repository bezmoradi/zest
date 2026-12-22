package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const glyphMCP = "⚙"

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
	add(span{glyphMCP + " ", m.th.command.Bold(true)}, m.reveal(action.Tool), m.th.command)
	if doors := action.Extension.OpenDoors(); len(doors) > 0 {
		add(span{"doors ", m.th.muted}, m.reveal(permission.DoorNames(doors)), m.th.plain)
	}
	for line := range strings.SplitSeq(m.revealExact(action.Extension.Input), "\n") {
		add(span{"  ", m.th.plain}, permission.MarkTabs(line), m.th.plain)
	}
}

func (m *model) commitMCPCall(callID string, call permission.MCPCall) {
	if m.mcpCalls == nil {
		m.mcpCalls = map[string]permission.MCPCall{}
	}
	m.mcpCalls[callID] = call
	m.commit(func() string {
		var lines []string
		m.addMCPCall(func(lead span, text string, style lipgloss.Style) {
			for _, l := range m.exactLines(lead, text, style) {
				lines = append(lines, spans(append([]span{l.lead}, l.parts...)...))
			}
		}, call)
		return strings.Join(lines, "\n")
	})
}

func (m *model) addMCPCall(add func(span, string, lipgloss.Style), call permission.MCPCall) {
	add(span{glyphMCP + " ", m.th.command.Bold(true)}, m.reveal(call.Server)+separator+m.reveal(call.Tool), m.th.command)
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
	lead := span{"  " + glyphResult + " ", m.th.muted}
	if o.IsError {
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		m.commitWrapped(lead, "the tool reported an error: "+reason, m.th.danger)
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
	m.commitWrapped(lead, text, m.th.success)
	return true
}
