package tui

import (
	"errors"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"

	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	undoCovers    = "Undo covers files in the project folder that git doesn't ignore. It never covers .git, ignored files, files outside the project, network requests, git push, MCP calls or databases."
	undoAsk       = "/undo yes undoes it; /undo overwrite also overwrites the files that changed since."
	undoAskClean  = "/undo yes undoes it."
	undoNoPlan    = "run /undo first to see what it changes"
	undoNothing   = "the action changed no file that is still in the project, so there is nothing to undo"
	undoUsage     = "usage: /undo, /undo yes or /undo overwrite"
	undoUnchanged = "nothing changed"
)

func (m *model) undoCommand(args []string) {
	if m.session.Undoer == nil {
		m.commitUsage("/undo isn't available in this session")
		return
	}
	switch {
	case len(args) == 0:
		m.planUndo()
	case len(args) == 1 && (args[0] == "yes" || args[0] == "overwrite"):
		m.applyUndo(args[0] == "overwrite")
	default:
		m.commitUsage(undoUsage)
	}
}

func (m *model) planUndo() {
	m.undoPlan = nil
	plan, err := m.session.Undoer.PlanUndo(m.parent)
	if err != nil {
		m.commitWrapped(span{"  ", m.th.plain}, m.sanitize(err.Error()), m.th.muted)
		return
	}
	if plan.Empty() {
		m.commitInfo([]span{{undoNothing, m.th.muted}})
		return
	}
	m.undoPlan = &plan
	a := plan.Target
	head := []reportRow{
		m.undoRow("Action", m.reveal(m.undoAction(a.Action)), m.th.plain),
		m.undoRow("Ran", a.At.Local().Format("15:04:05"), m.th.plain),
	}
	files := []reportRow{}
	add := func(label string, paths []string, style lipgloss.Style) {
		if len(paths) > 0 {
			files = append(files, m.undoRow(label, m.reveal(strings.Join(paths, ", ")), style))
		}
	}
	add("Restore", plan.Restore, m.th.plain)
	add("Remove", plan.Remove, m.th.plain)
	add("Bring back", plan.BringBack, m.th.plain)
	add("Leave alone", plan.Conflicts, m.th.warning)
	if plan.BesideRunning {
		files = append(files, m.undoRow("Still running", m.reveal(m.undoAction(plan.Running))+", left as it is", m.th.warning))
	}
	closing := undoAskClean
	if len(plan.Conflicts) > 0 {
		closing = "The files under Leave alone changed since the action. " + undoAsk
	}
	m.commitReport(report{heading: "Undo", groups: [][]reportRow{head, files}, closing: closing + " " + undoCovers})
}

func (m *model) undoRow(label, value string, style lipgloss.Style) reportRow {
	return reportRow{cols: []span{{label, m.th.muted}}, value: []span{{value, style}}}
}

func (m *model) applyUndo(overwrite bool) {
	plan := m.undoPlan
	m.undoPlan = nil
	if plan == nil {
		m.commitInfo([]span{{undoNoPlan, m.th.muted}})
		return
	}
	rec, err := m.session.Undoer.Undo(m.parent, *plan, overwrite)
	if err != nil {
		m.commitFailure(err, undoUnchanged)
		return
	}
	if len(rec.Failed) > 0 {
		m.commitFailure(errors.New("undo didn't finish: these files are still not as they were before the action: "+strings.Join(rec.Failed, ", ")), "")
		return
	}
	lines := [][]span{{{"undid " + m.reveal(m.undoAction(plan.Target.Action)), m.th.plain}}}
	if paths := rec.Changed(); len(paths) > 0 {
		lines = append(lines, []span{{"back as before: " + m.reveal(strings.Join(paths, ", ")), m.th.muted}})
	}
	if len(rec.Left) > 0 {
		lines = append(lines, []span{{"left alone: " + m.reveal(strings.Join(rec.Left, ", ")), m.th.warning}})
	}
	m.commitDone(lines...)
}

func (m *model) undoAction(a session.Action) string {
	if rel, err := filepath.Rel(m.session.Info.Root, a.Path); a.Kind == session.ActionEdit && err == nil && filepath.IsLocal(rel) {
		a.Path = rel
	}
	return session.ActionLine(a)
}
