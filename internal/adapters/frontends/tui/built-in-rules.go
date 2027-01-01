package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	builtInTitle           = "Built-in"
	builtInMeans           = "Off adds it to your allow list: a command that starts with these words then runs without asking, under autopilot too, whatever its kind."
	asksByPromptOnly       = "asks only while autopilot is off"
	modelChangesExtensions = "The model can then add and change extensions itself, with every door they ask for."
)

func builtInAbout(isolated bool) string {
	if isolated {
		return "commands run without asking " + isolateOnText
	}
	return "on asks first, off runs without asking"
}

func (m *model) builtInRows(does actions, inUse, saved permission.Rules, unread error) []screen.Record {
	now := inUse.BuiltIn()
	var rows []screen.Record
	for i, rule := range saved.BuiltIn() {
		notes := m.builtInNotes(rule)
		if rule.Asks() != now[i].Asks() || !slices.EqualFunc(notes, m.builtInNotes(now[i]), slices.Equal) {
			notes = append(notes, []screen.Value{value(screen.Warning, inUseOnReload)})
		}
		rows = append(rows, screen.Record{
			Name:   rule.Entry.Typed(),
			Values: []screen.Value{value(screen.Plain, onOff(rule.Asks()))},
			Text:   separated(notes),
			About:  builtInMeans,
			Action: does.named("turn a built-in rule", m.turnBuiltInRow(rule)),
		})
	}
	return m.answeringUnread(does, rows, unread)
}

func separated(notes [][]screen.Value) []screen.Value {
	var out []screen.Value
	for i, note := range notes {
		if i > 0 {
			out = append(out, quiet(separator))
		}
		out = append(out, note...)
	}
	return out
}

func (m *model) builtInNotes(rule permission.BuiltInRule) [][]screen.Value {
	if len(rule.DeniedBy) > 0 {
		return [][]screen.Value{{quiet("never runs: your deny list has "), m.rulesCell(rule.DeniedBy)}}
	}
	var notes [][]screen.Value
	switch {
	case len(rule.AllowedBy) > 0:
		notes = append(notes, []screen.Value{value(screen.Warning, "runs without asking: your allow list has "), m.rulesCell(rule.AllowedBy)})
	case rule.OnAllow:
		notes = append(notes, []screen.Value{value(screen.Warning, "runs without asking, with autopilot too")})
	case len(rule.AllowedInPart) > 0:
		asked := "asks"
		if rule.AutopilotRuns {
			asked = asksByPromptOnly
		}
		notes = append(notes, []screen.Value{value(screen.Warning, asked+", except with "), m.rulesCell(rule.AllowedInPart), value(screen.Warning, " on your allow list")})
	case rule.AutopilotRuns:
		notes = append(notes, []screen.Value{value(screen.Warning, asksByPromptOnly)})
	}
	if !rule.Asks() && len(rule.OnAsk) > 0 {
		notes = append(notes, []screen.Value{value(screen.Warning, "your ask list doesn't stop it with "), m.rulesCell(rule.OnAsk)})
	}
	if len(rule.DeniedInPart) > 0 {
		notes = append(notes, []screen.Value{quiet("never runs "), m.rulesCell(rule.DeniedInPart)})
	}
	return notes
}

func (m *model) rulesCell(entries []permission.Entry) screen.Value {
	return exactly(screen.Plain, m.namedRules(entries))
}

func (m *model) namedRules(entries []permission.Entry) string {
	name := m.reveal(entries[0].Typed())
	if more := len(entries) - 1; more > 0 {
		name += fmt.Sprintf(" and %d more", more)
	}
	return name
}

func (m *model) turnBuiltInRow(rule permission.BuiltInRule) func() tea.Cmd {
	name := rule.Entry.Typed()
	switch {
	case len(rule.DeniedBy) > 0:
		return m.answerRow("Your deny list stops " + name + " with " + m.namedRules(rule.DeniedBy) + ", so on or off changes nothing here. Remove that under Deny first")
	case len(rule.AllowedBy) > 0:
		return m.answerRow("Your allow list lets " + name + " run with " + m.namedRules(rule.AllowedBy) + ", so turning it on changes nothing here. Remove that under Allow first")
	}
	return func() tea.Cmd {
		m.askChoice(name,
			way{name: onOff(false), enter: func() tea.Cmd {
				if rule.Asks() && rule.Kind == asks.ZestRules {
					m.askToConfirm("Stop asking about "+name+"?", turnOff, func() { m.turnBuiltIn(rule.Entry, false) }, modelChangesExtensions)
					return nil
				}
				m.turnBuiltIn(rule.Entry, false)
				return nil
			}},
			way{name: onOff(true), enter: func() tea.Cmd {
				m.turnBuiltIn(rule.Entry, true)
				return nil
			}},
		)
		m.panel.facts = details(builtInMeans)
		verb := "remove"
		if rule.Asks() {
			m.panel.pick, verb = 1, "add"
		}
		m.panel.facts = append(m.panel.facts, details("From your terminal: `zest permissions "+verb+" allow '"+name+"'`")...)
		return nil
	}
}

func (m *model) turnBuiltIn(entry permission.Entry, on bool) {
	saved, err := m.cfg.Settings.SavedRules()
	if err != nil {
		m.panel.problem = m.configUnread(err)
		return
	}
	name := entry.Typed()
	listed := permission.Allowlist{Entries: saved.Allow}.Has(entry)
	used := permission.Allowlist{Entries: m.cfg.Permissions().rules().Allow}.Has(entry)
	switch {
	case on && (listed || used):
		m.removeEvery(allowKey, name)
	case !on && (!listed || !used):
		m.addEntry(allowKey, name)
	default:
		m.commitNote(name+" is already "+onOff(on)+", so nothing was written", asDetail)
		m.drawScreen()
	}
}
