package tui

import (
	"path/filepath"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

func (m *model) commitSkillRead(o agentdomain.Outcome, read permission.SkillRead) {
	name := m.revealLine(read.Name)
	if read.File != "" {
		name += " " + m.revealLine(read.File)
	}
	if o.Status == agentdomain.StatusCompleted && !o.IsError {
		m.commitOutcome("loaded skill "+name+m.session.Skills.Whose(read.Name), asDone|fixedColors)
		return
	}
	reason, _, _ := strings.Cut(m.sanitize(o.Reason()), "\n")
	m.commitOutcome("couldn't load skill "+name+": "+reason, asError)
}

func (m *model) skillsCommand(args []string) {
	if len(args) > 0 {
		m.commitError("usage: `/skills`, with no arguments")
		return
	}
	if m.cfg.Clean {
		m.commitNote("skills are off for this run: Zest started with `--clean`", asDetail)
		return
	}
	skills := m.session.Skills
	userFolder := shortPath(m.reveal(skills.UserFolder), m.home)
	projectFolder := shortPath(m.reveal(skills.ProjectFolder), m.home)
	builtIn := m.builtInSkills(skills)
	if skills.NoneInstalled() {
		var where []screen.Record
		if skills.UserFolder != "" {
			where = append(where, exactRow("Yours", userFolder))
		}
		if skills.ProjectFolder != "" {
			where = append(where, exactRow("This project's", projectFolder))
		}
		m.showReport(screen.Report{
			Groups:  []screen.ReportGroup{builtIn, {Records: where}, {Records: m.skillWarnings(skills)}},
			Closing: "No other skills found: " + agentdomain.SkillPlace + "one of these, and `/reload` or the next new session finds it",
		})
		return
	}
	does := actions{}
	var groups []screen.ReportGroup
	for _, scope := range []struct{ name, title, shown string }{
		{instructions.ScopeUser.String(), "Yours", userFolder},
		{instructions.ScopeProject.String(), "This project's", projectFolder},
	} {
		group := screen.ReportGroup{Title: scope.title, Note: scope.shown}
		for _, e := range skills.Entries {
			if e.Scope == scope.name {
				group.Records = append(group.Records, m.skillRow(skills, e))
			}
		}
		groups = append(groups, group)
	}
	groups = append(groups, builtIn)
	for i := range groups {
		groups[i].Records = m.startable(does, groups[i].Records, m.skillItems())
	}
	m.showStartable(does, screen.Report{Groups: append(groups, screen.ReportGroup{Records: m.skillWarnings(skills)})})
}

func (m *model) builtInSkills(skills agentdomain.Skills) screen.ReportGroup {
	group := screen.ReportGroup{Title: "Built into Zest"}
	for _, e := range skills.Entries {
		if e.BuiltIn() {
			group.Records = append(group.Records, m.skillRow(skills, e))
		}
	}
	return group
}

func (m *model) skillRow(skills agentdomain.Skills, e agentdomain.SkillEntry) screen.Record {
	about := []string{m.sanitize(e.Description)}
	for _, note := range skills.Notes(e) {
		about = append(about, m.revealLine(note))
	}
	return screen.Record{Name: skills.ListedName(m.revealLine(e.Name)), Text: []screen.Value{exactly(screen.Muted, strings.Join(about, separator))}}
}

func (m *model) skillWarnings(skills agentdomain.Skills) []screen.Record {
	rows := warningRows(skills.Clashes())
	shorten := foldersShortened(skills.UserFolder, skills.ProjectFolder, instructions.SkillsFolder(""), m.home)
	return append(rows, warningRows(m.shortened(skills.Notices, shorten))...)
}

func (m *model) shortened(notices []string, shorten *strings.Replacer) []string {
	out := make([]string, 0, len(notices))
	for _, notice := range notices {
		out = append(out, m.sanitize(shorten.Replace(notice)))
	}
	return out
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
		m.commitOutcome(what, asDone|fixedColors)
		return
	}
	reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
	m.commitOutcome("couldn't look in the toolbox: "+reason, asError)
}
