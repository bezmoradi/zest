package tui

import (
	"path/filepath"
	"slices"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const commandOnlyMark = "command only"

func (m *model) commitSkillRead(o agentdomain.Outcome, read permission.SkillRead) {
	name := m.reveal(read.Name)
	if read.File != "" {
		name += " " + m.reveal(read.File)
	}
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.commitInfo([]span{{glyphResult + " ", m.th.muted}, {"loaded skill ", m.th.muted}, {name, m.th.plain}, {m.session.Skills.Whose(read.Name), m.th.muted}})
		return
	}
	reason, _, _ := strings.Cut(m.sanitize(o.Reason()), "\n")
	m.commitWrapped(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "couldn't load skill "+name+": "+reason, m.th.danger)
}

func (m *model) skillsCommand(args []string) {
	if len(args) > 0 {
		m.commitUsage("usage: /skills, with no arguments")
		return
	}
	if m.cfg.Clean {
		m.commitInfo([]span{{"skills are off for this run: Zest started with --clean", m.th.muted}})
		return
	}
	skills := m.session.Skills
	userFolder := shortPath(m.reveal(skills.UserFolder), m.home)
	projectFolder := shortPath(m.reveal(skills.ProjectFolder), m.home)
	builtIn := m.builtInSkills(skills)
	if !slices.ContainsFunc(skills.Entries, func(e agentdomain.SkillEntry) bool { return !e.BuiltIn() }) {
		var where []reportRow
		if skills.UserFolder != "" {
			where = append(where, m.skillFolderRow("Yours", userFolder))
		}
		if skills.ProjectFolder != "" {
			where = append(where, m.skillFolderRow("This project's", projectFolder))
		}
		m.commitReport(report{
			heading: "Skills",
			groups:  [][]reportRow{builtIn, where, m.skillWarnings(skills)},
			closing: "No skills found: put a skill's folder, holding its SKILL.md, in one of these, and the next new session finds it",
		})
		return
	}
	var groups [][]reportRow
	for _, scope := range []struct{ name, title, folder string }{
		{instructions.ScopeUser.String(), "Yours (" + userFolder + ")", skills.UserFolder},
		{instructions.ScopeProject.String(), "This project's (" + projectFolder + ")", skills.ProjectFolder},
	} {
		group := []reportRow{{value: []span{{scope.title, m.th.muted}}}}
		for _, e := range skills.Entries {
			if e.Scope == scope.name {
				group = append(group, m.skillRow(e, scope.folder))
			}
		}
		if len(group) > 1 {
			groups = append(groups, group)
		}
	}
	m.commitReport(report{heading: "Skills", groups: append(groups, builtIn, m.skillWarnings(skills))})
}

func (m *model) builtInSkills(skills agentdomain.Skills) []reportRow {
	var rows []reportRow
	for _, e := range skills.Entries {
		if !e.BuiltIn() {
			continue
		}
		if rows == nil {
			rows = append(rows, reportRow{value: []span{{"Built into Zest", m.th.muted}}})
		}
		rows = append(rows, m.skillRow(e, ""))
	}
	return rows
}

func (m *model) skillFolderRow(label, folder string) reportRow {
	return reportRow{cols: []span{{label, m.th.muted}}, value: []span{{folder, m.th.plain}}}
}

func (m *model) skillRow(e agentdomain.SkillEntry, scopeFolder string) reportRow {
	value := []span{{m.sanitize(e.Description), m.th.plain}}
	if e.CommandOnly {
		value = append(value, span{separator + commandOnlyMark, m.th.muted})
	}
	if folder, err := filepath.Rel(scopeFolder, e.Folder); err == nil && !e.BuiltIn() && folder != e.Name {
		value = append(value, span{separator + "folder " + m.reveal(folder), m.th.muted})
	}
	return reportRow{cols: []span{{m.reveal(e.Name), m.th.accentRegular}}, value: value}
}

func (m *model) skillWarnings(skills agentdomain.Skills) []reportRow {
	rows := m.warningRows(m.skillProblems())
	shorten := foldersShortened(skills.UserFolder, skills.ProjectFolder, instructions.SkillsFolder(""), m.home)
	return append(rows, m.warningRows(m.shortened(skills.Notices, shorten))...)
}

func (m *model) shortened(notices []string, shorten *strings.Replacer) []string {
	out := make([]string, 0, len(notices))
	for _, notice := range notices {
		out = append(out, m.sanitize(shorten.Replace(notice)))
	}
	return out
}

func (m *model) warningRows(texts []string) []reportRow {
	rows := make([]reportRow, 0, len(texts))
	for _, text := range texts {
		rows = append(rows, reportRow{mark: span{glyphNotice + " ", m.th.warning.Bold(true)}, value: []span{{text, m.th.warning}}})
	}
	return rows
}

func foldersShortened(user, project, inProject, home string) *strings.Replacer {
	var pairs []string
	for _, folder := range [][2]string{
		{user, shortPath(user, home)},
		{project, inProject},
	} {
		if folder[0] != "" {
			pairs = append(pairs, folder[0]+string(filepath.Separator), folder[1]+string(filepath.Separator))
		}
	}
	return strings.NewReplacer(pairs...)
}

func (m *model) commitToolboxResult(o agentdomain.Outcome, lookup permission.ToolboxLookup) {
	what := m.sanitize(lookup.Describe())
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.commitInfo([]span{{glyphResult + " ", m.th.muted}, {what, m.th.muted}})
		return
	}
	reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
	m.commitWrapped(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "couldn't look in the toolbox: "+reason, m.th.danger)
}
