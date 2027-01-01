package domain

import (
	"fmt"
	"slices"
	"strings"
)

const (
	HeaderProduct = "product"
	HeaderVersion = "version"
	GuideTip      = "guide-tip"

	StatusReport  = "status"
	ContextReport = "context"

	StatusSession      = "session"
	StatusFolder       = "folder"
	StatusProvider     = "provider"
	StatusModel        = "model"
	StatusExplore      = "explore"
	StatusBuilder      = "builder"
	StatusContext      = "context"
	StatusInstructions = "instructions"
	StatusCost         = "cost"
	StatusTokens       = "tokens"
	StatusCache        = "cache"
	StatusCommands     = "commands"
	StatusEdits        = "edits"

	ContextUsed            = "used"
	ContextFree            = "free"
	ContextSystemPrompt    = "system-prompt"
	ContextToolDefinitions = "tool-definitions"
	ContextSkillsList      = "skills-list"
	ContextInstructions    = "instructions"
	ContextLoadedSkills    = "loaded-skills"
	ContextMessages        = "messages"
	ContextOther           = "other"
)

type ReportRows struct {
	Report string
	Groups [][]string
}

type fixedRow struct {
	report string
	row    string
}

func standardReports() []ReportRows {
	return []ReportRows{
		{Report: StatusReport, Groups: [][]string{
			{StatusSession, StatusFolder, StatusProvider, StatusModel, StatusExplore, StatusBuilder, StatusContext, StatusInstructions},
			{StatusCost, StatusTokens, StatusCache},
		}},
		{Report: ContextReport, Groups: [][]string{
			{ContextUsed, ContextFree},
			{ContextSystemPrompt, ContextToolDefinitions, ContextSkillsList, ContextInstructions, ContextLoadedSkills, ContextMessages, ContextOther},
		}},
	}
}

func fixedReports() []string {
	return []string{"permissions", "undo", "fork"}
}

func fixedRows() []fixedRow {
	return []fixedRow{{StatusReport, StatusCommands}, {StatusReport, StatusEdits}}
}

func hideable() []string {
	names := []string{HeaderProduct, HeaderVersion, GuideTip}
	for _, report := range standardReports() {
		for _, row := range slices.Concat(report.Groups...) {
			names = append(names, report.Report+"."+row)
		}
	}
	return names
}

func (l Layout) RowsOf(report string) [][]string {
	return l.Reports[slices.IndexFunc(l.Reports, func(r ReportRows) bool { return r.Report == report })].Groups
}

func errNoRow(report, row string) error {
	standard := standardReports()
	at := slices.IndexFunc(standard, func(r ReportRows) bool { return r.Report == report })
	switch {
	case slices.Contains(fixedReports(), report), slices.Contains(fixedRows(), fixedRow{report, row}):
		return fmt.Errorf("%q can't stand in a theme, since it says how freely Zest may act or asks before it changes something", strings.TrimSuffix(report+"."+row, "."))
	case at < 0:
		names := make([]string, 0, len(standard))
		for _, r := range standard {
			names = append(names, r.Report)
		}
		return fmt.Errorf("no report whose rows a theme may change is called %q; the reports are %s", report, listed(names))
	}
	return fmt.Errorf("no row of %s is called %q; the rows are %s", report, row, listed(slices.Concat(standard[at].Groups...)))
}

func arrangeReports(wished []ReportRows, hidden []string) ([]ReportRows, error) {
	arranged := standardReports()
	for _, wish := range wished {
		at := slices.IndexFunc(arranged, func(r ReportRows) bool { return r.Report == wish.Report })
		if at < 0 {
			return nil, fmt.Errorf("reports.%s: %w", wish.Report, errNoRow(wish.Report, ""))
		}
		groups, err := wish.groups(arranged[at], hidden)
		if err != nil {
			return nil, fmt.Errorf("reports.%s: %w", wish.Report, err)
		}
		arranged[at].Groups = groups
	}
	for at, report := range arranged {
		for i, group := range report.Groups {
			arranged[at].Groups[i] = slices.DeleteFunc(group, func(row string) bool { return slices.Contains(hidden, report.Report+"."+row) })
		}
	}
	return arranged, nil
}

func (r ReportRows) groups(standard ReportRows, hidden []string) ([][]string, error) {
	if len(r.Groups) == 0 || len(r.Groups) > len(standard.Groups) {
		return nil, fmt.Errorf("it has %d groups, and must have 1 to %d, so that what Zest says under them stays in sight", len(r.Groups), len(standard.Groups))
	}
	groups := make([][]string, 0, len(r.Groups))
	placed := map[string]bool{}
	for _, group := range r.Groups {
		for _, row := range group {
			switch {
			case !slices.Contains(slices.Concat(standard.Groups...), row):
				return nil, errNoRow(r.Report, row)
			case placed[row]:
				return nil, fmt.Errorf("%q is named twice", row)
			case slices.Contains(hidden, r.Report+"."+row):
				return nil, fmt.Errorf("%q is hidden and has a place", row)
			}
			placed[row] = true
		}
		groups = append(groups, slices.Clone(group))
	}
	for _, group := range standard.Groups {
		before := ""
		for _, row := range group {
			if !placed[row] {
				putBehind(groups, before, row)
			}
			if !slices.Contains(hidden, r.Report+"."+row) {
				before = row
			}
		}
	}
	return groups, nil
}

func putBehind(groups [][]string, before, row string) {
	for i, group := range groups {
		if at := slices.Index(group, before); at >= 0 {
			groups[i] = slices.Insert(group, at+1, row)
			return
		}
	}
	last := len(groups) - 1
	groups[last] = append(groups[last], row)
}

func SaysHowFreely(setting string) bool {
	return slices.Contains([]string{"agent.autopilot", "permissions.autopilot_asks", "agent.read_only", "shell.runner"}, setting)
}
