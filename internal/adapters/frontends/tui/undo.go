package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	undoCovers    = "Undo covers files in the project folder that git doesn't ignore. It never covers .git, ignored files, files outside the project, network requests, git push, MCP calls or databases."
	undoAsk       = "/undo yes undoes it; /undo overwrite also overwrites the files that changed since."
	undoAskClean  = "/undo yes undoes it."
	undoNoPlan    = "run /undo first to see what it changes"
	undoNothing   = "the task changed no file that is still in the project, so there is nothing to undo"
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
		m.undoRow("Task", m.reveal(a.Line()), m.th.plain),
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
		files = append(files, m.undoRow("Still running", m.reveal(plan.Running)+", left as it is", m.th.warning))
	}
	closing := undoAskClean
	if len(plan.Conflicts) > 0 {
		closing = "The files under Leave alone changed since the task. " + undoAsk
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
	m.showUndo(plan.Target, rec, err)
}

func (m *model) showUndo(target session.Undoable, rec session.UndoRecord, err error) {
	if err != nil && len(rec.Changed()) == 0 && len(rec.Failed) == 0 {
		m.commitFailure(err, undoUnchanged)
		return
	}
	var details []span
	if paths := rec.Changed(); len(paths) > 0 {
		details = append(details, span{"back as before: " + m.reveal(strings.Join(paths, ", ")), m.th.muted})
	}
	if len(rec.Failed) > 0 {
		details = append(details, span{"still not as before: " + m.reveal(strings.Join(rec.Failed, ", ")), m.th.warning})
	}
	if len(rec.Left) > 0 {
		details = append(details, span{"left alone: " + m.reveal(strings.Join(rec.Left, ", ")), m.th.warning})
	}
	if err == nil && len(rec.Failed) == 0 {
		lines := [][]span{{{"undid the task " + m.reveal(target.Named()), m.th.plain}}}
		for _, d := range details {
			lines = append(lines, []span{d})
		}
		m.commitDone(lines...)
		return
	}
	text := "the undo of the task " + m.reveal(target.Named()) + " didn't finish"
	if err != nil {
		text += ": " + m.sanitize(err.Error())
	}
	m.commitWrapped(span{glyphError + " ", m.th.danger.Bold(true)}, text, m.th.danger)
	for _, d := range details {
		m.commitWrapped(span{"  ", m.th.plain}, d.text, d.style)
	}
}
