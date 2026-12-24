package tui

import (
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	glyphBuild     = "⚒"
	glyphBuildDiff = "±"
)

func (m *model) commitBuildCall(callID string, a permission.Action) {
	m.explores[callID] = exploreStart{at: time.Now(), cost: m.usage.CostMicroUSD, build: a.Kind == permission.ActionBuild, costless: a.Kind != permission.ActionBuild}
	glyph, text := glyphBuild+" ", "build "+m.reveal(strings.TrimSpace(a.Task))
	switch a.Kind {
	case permission.ActionBuildDiff:
		glyph, text = glyphBuildDiff+" ", strings.TrimSpace("build_diff "+m.revealLine(a.DiffPath))
	case permission.ActionBuildReport:
		text = agentdomain.BuildReportTool
	}
	first, _, more := strings.Cut(text, "\n")
	if more {
		first += " …"
	}
	m.commitWrapped(span{glyph, m.th.command.Bold(true)}, first, m.th.command)
}

func (m *model) builderEvent(ev agentdomain.Event) bool {
	return ev.ParentCallID != "" && ev.Kind == agentdomain.EventAssistantText
}

func (m *model) commitBuildReport(r *agentdomain.HandoffReport) {
	if r == nil {
		return
	}
	style := m.th.success
	if r.Outcome() != agentdomain.ReportComplete {
		style = m.th.danger
	}
	lead := span{"  ", m.th.muted}
	m.commitWrapped(lead, m.sanitize(r.Headline()), style)
	statuses := r.Statuses()
	for i, t := range r.Tasks {
		s := statuses[i]
		line := "[" + t.ID + "] missing"
		if s.ID != "" {
			evidence, _, _ := strings.Cut(strings.TrimSpace(s.Evidence), "\n")
			line = "[" + t.ID + "] " + string(s.Status)
			if evidence != "" {
				line += ": " + evidence
			}
		}
		m.commitWrapped(lead, m.sanitize(line), m.th.muted)
	}
	if r.Unchanged {
		m.commit(func() string { return strings.Join(m.unchangedBuildLines(), "\n") })
	}
}

func (m *model) unchangedBuildLines() []string {
	return gutter(span{"  ", m.th.muted}, "  ", wrapLines(agentdomain.BuildUnchanged, m.width-2), m.th.muted)
}
