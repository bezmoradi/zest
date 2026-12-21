package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const glyphRead = "◇"

func (a *pendingApproval) isRead() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.Kind == permission.ActionRead
}

func searchTitle(where permission.Location) string {
	if where == permission.LocationOutside {
		return "Search outside the project?"
	}
	return "Search inside the project?"
}

func (a *pendingApproval) isSearch() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.Kind == permission.ActionSearch
}

func (m *model) commitSearch(o agentdomain.Outcome, action permission.Action) {
	what := m.revealLine(action.Search.Describe(action.Read.Shown))
	switch {
	case o.Status == agentdomain.StatusCompleted && !o.IsError:
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, "search "+what+", "+m.sanitize(o.Summary), m.th.success)
	case o.Status == agentdomain.StatusNotRun || o.Status == agentdomain.StatusCancelled:
		m.commitResult(o)
	default:
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, "couldn't search "+what+": "+reason, m.th.danger)
	}
}

func (m *model) addSearch(add func(span, string, lipgloss.Style), action permission.Action) {
	th := m.th
	read := action.Read
	path := m.revealLine(read.Shown)
	where := read.Where()
	lead := span{glyphRead + " ", th.command.Bold(true)}
	if cellWidth(path+separator+where) <= m.width-4 {
		add(lead, path+separator+where, th.plain)
	} else {
		add(lead, path, th.plain)
		add(span{"  ", th.plain}, strings.TrimLeft(separator, " ")+where, th.plain)
	}
	if read.Linked {
		add(span{"  ", th.plain}, "leads to "+m.revealLine(read.Real), th.warning)
	}
	add(span{"  ", th.plain}, m.revealLine(action.Search.Describe("")), th.muted)
}

func (m *model) commitFileRead(o agentdomain.Outcome, read permission.FileRead) {
	path := m.revealLine(read.Shown)
	switch {
	case o.Status == agentdomain.StatusCompleted && !o.IsError:
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, "read "+path+", "+m.sanitize(o.Summary), m.th.success)
	case o.Status == agentdomain.StatusNotRun || o.Status == agentdomain.StatusCancelled:
		m.commitResult(o)
	case o.Summary != "":
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, m.sanitize(o.Summary), m.th.danger)
	default:
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, "couldn't read "+path+": "+reason, m.th.danger)
	}
}

func (m *model) addRead(add func(span, string, lipgloss.Style), read permission.FileRead) {
	th := m.th
	path := m.revealLine(read.Shown)
	where := read.Where()
	lead := span{glyphRead + " ", th.command.Bold(true)}
	if cellWidth(path+separator+where) <= m.width-4 {
		add(lead, path+separator+where, th.plain)
	} else {
		add(lead, path, th.plain)
		add(span{"  ", th.plain}, strings.TrimLeft(separator, " ")+where, th.plain)
	}
	if read.Linked {
		add(span{"  ", th.plain}, "leads to "+m.revealLine(read.Real), th.warning)
	}
	add(span{"  ", th.plain}, read.Range(), th.muted)
}
