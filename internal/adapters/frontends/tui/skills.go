package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (m *model) commitSkillRead(o agentdomain.Outcome, read permission.SkillRead) {
	name := m.reveal(read.Name)
	if read.File != "" {
		name += " " + m.reveal(read.File)
	}
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.commitInfo([]span{{glyphResult + " ", m.th.muted}, {"loaded skill ", m.th.muted}, {name, m.th.plain}})
		return
	}
	reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
	m.commitWrapped(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "couldn't load skill "+name+": "+reason, m.th.danger)
}

func (m *model) skillsCommand(args []string) {
	if len(args) > 0 {
		m.commitInfo([]span{{"usage: /skills, with no arguments", m.th.danger}})
		return
	}
	skills := m.session.Skills
	if len(skills.Entries) == 0 {
		m.commitInfo(m.skillsHint(skills)...)
	} else {
		nameWidth, scopeWidth := 0, 0
		for _, e := range skills.Entries {
			nameWidth = max(nameWidth, ansi.StringWidth(m.reveal(e.Name)))
			scopeWidth = max(scopeWidth, ansi.StringWidth(e.Scope))
		}
		pad := func(s string, width int) string { return s + strings.Repeat(" ", width-ansi.StringWidth(s)+2) }
		rows := [][]span{{{"skills", m.th.strong}, {fmt.Sprintf(" (%d)", len(skills.Entries)), m.th.muted}}}
		for _, e := range skills.Entries {
			rows = append(rows, []span{
				{pad(m.reveal(e.Name), nameWidth), m.th.accent},
				{pad(e.Scope, scopeWidth), m.th.muted},
				{m.reveal(e.Folder), m.th.plain},
			})
		}
		m.commitInfo(rows...)
	}
	for _, notice := range skills.Notices {
		m.commitWarning(m.sanitize(notice))
	}
}

func (m *model) skillsHint(skills agentdomain.Skills) [][]span {
	rows := [][]span{
		{{"no skills found", m.th.strong}},
		{{"put a skill's folder, holding its SKILL.md, in one of these; the next new session finds it", m.th.plain}},
	}
	if skills.UserFolder != "" {
		rows = append(rows, []span{{"yours, for every project  ", m.th.muted}, {m.reveal(skills.UserFolder), m.th.plain}})
	}
	if skills.ProjectFolder != "" {
		rows = append(rows, []span{{"the project's             ", m.th.muted}, {m.reveal(skills.ProjectFolder), m.th.plain}})
	}
	return rows
}
