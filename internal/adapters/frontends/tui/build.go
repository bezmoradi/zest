package tui

import (
	"cmp"
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (m *model) commitBuildCall(callID string, a permission.Action) {
	m.explores[callID] = exploreStart{at: time.Now(), cost: m.spent, build: a.Kind == permission.ActionBuild, correction: a.Kind == permission.ActionBuildMessage, costless: a.Kind != permission.ActionBuild}
	mark, text := buildCall, "build "+m.reveal(strings.TrimSpace(a.Task))
	switch a.Kind {
	case permission.ActionBuild:
		m.buildAsked = cmp.Or(m.builderWork().CallID, callID)
	case permission.ActionBuildMessage:
		m.commitCall(buildCall, "to the builder: \""+m.reveal(a.Task)+"\"", asCommand)
		return
	case permission.ActionBuildDiff:
		mark, text = buildDiffCall, strings.TrimSpace("build_diff "+m.revealLine(a.DiffPath))
	case permission.ActionBuildReport:
		text = agentdomain.BuildReportTool
	}
	first, _, more := strings.Cut(text, "\n")
	if more {
		first += ellipsis
	}
	m.commitCall(mark, first, asCommand)
}

func (m *model) commitBuildReport(r *agentdomain.HandoffReport) {
	if r == nil {
		return
	}
	how := asDone
	if r.Outcome() != agentdomain.ReportComplete {
		how = asError
	}
	m.commitNote(m.sanitize(r.Headline()), how)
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
		m.commitNote(m.sanitize(line), asDetail)
	}
	for _, fact := range r.Facts() {
		m.commitNote(m.revealLine(fact), asDetail)
	}
}

func (m *model) buildFactLines(facts []string) func() []string {
	shown := make([]string, len(facts))
	for i, fact := range facts {
		shown[i] = m.revealLine(fact)
	}
	return func() []string {
		var lines []string
		for _, fact := range shown {
			lines = append(lines, m.look.noteLines(m.width, fact)...)
		}
		return lines
	}
}
