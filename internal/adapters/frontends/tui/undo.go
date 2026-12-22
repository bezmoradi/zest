package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	undoCovers    = "Undo covers files in the project folder that git doesn't ignore. It never covers .git, ignored files, files outside the project, network requests, git push, MCP calls or databases."
	undoAsk       = "/undo yes undoes it; /undo overwrite also overwrites the files that changed since."
	undoAskFolder = "What is listed under Leave alone changed since the task. /undo yes undoes it; /undo overwrite also puts that back."
	undoFolders   = "A path that ends in / is a folder, and only its permissions go back."
	undoAskClean  = "/undo yes undoes it."
	undoApart     = "No edit of the task touched these. They changed while it ran, so some may be your own"
	undoFinal     = "This can't be undone."
	undoCommits   = "Commits and staged changes made since the task began stay as they are."
	undoUnsure    = "Zest couldn't tell whether commits or staged changes were made since the task began; any stay as they are."
	undoUncovered = "What is listed under Not covered stays as the task's edits left it. /undo yes undoes the rest."
	undoStays     = "What is listed under Not covered stays as it is. /undo yes undoes the rest."
	undoPassOver  = "What is listed under Not covered stays as it is. /undo yes passes over this task, so the next /undo offers the task before it."
	undoInRepo    = " (in a git repository now, where /undo writes nothing)"
	undoNoPlan    = "run /undo first to see what it changes"
	undoUsage     = "usage: /undo, /undo yes or /undo overwrite"
	undoUnchanged = "nothing changed"
	hintUndoing   = "/undo is working: wait for it"
	hintForking   = "/fork is undoing tasks: wait for it"
)

type undoPlannedMsg struct {
	plan session.UndoPlan
	err  error
}

type undoneMsg struct {
	plan session.UndoPlan
	rec  session.UndoRecord
	err  error
}

type openedMsg struct {
	undoer sessionports.Undoer
	notice string
}

func (m *model) waitOpened() tea.Cmd {
	undoer, ctx := m.session.Undoer, m.parent
	if undoer == nil {
		return nil
	}
	return func() tea.Msg { return openedMsg{undoer: undoer, notice: undoer.Opened(ctx)} }
}

func (m *model) undoCommand(args []string) tea.Cmd {
	if m.session.Undoer == nil {
		m.commitUsage("/undo isn't available in this session")
		return nil
	}
	switch {
	case len(args) == 0:
		return m.planUndo()
	case len(args) == 1 && (args[0] == "yes" || args[0] == "overwrite"):
		return m.applyUndo(args[0] == "overwrite")
	default:
		m.commitUsage(undoUsage)
		return nil
	}
}

func (m *model) planUndo() tea.Cmd {
	m.undoPlan = nil
	undoer, ctx := m.session.Undoer, m.parent
	return m.startUndoing(hintUndoing, func() tea.Msg {
		plan, err := undoer.PlanUndo(ctx)
		return undoPlannedMsg{plan: plan, err: err}
	})
}

func (m *model) startUndoing(hint string, work tea.Cmd) tea.Cmd {
	m.undoing = hint
	return tea.Batch(work, m.setHint(hint, false))
}

func (m *model) stopUndoing() {
	if m.hint == m.undoing {
		m.clearHint()
	}
	m.undoing = ""
}

func (m *model) onUndoPlanned(msg undoPlannedMsg) tea.Cmd {
	m.stopUndoing()
	m.showUndoPlan(msg.plan, msg.err)
	return m.wakeIfDue()
}

func (m *model) showUndoPlan(plan session.UndoPlan, err error) {
	if err != nil {
		m.commitWrapped(span{"  ", m.th.plain}, m.sanitize(err.Error()), m.th.muted)
		return
	}
	m.undoPlan = &plan
	a := plan.Target
	head := []reportRow{
		m.undoRow("Task", m.reveal(a.Line()), m.th.plain),
		m.undoRow("Ran", clockUTC(a.At), m.th.plain),
	}
	byEdits, whileItRan := plan.ByEdits(), plan.WhileItRan()
	files := m.undoRows(byEdits)
	if len(plan.NotCovered) > 0 {
		files = append(files, m.undoRow("Not covered", m.reveal(strings.Join(plan.NotCovered, ", ")), m.th.warning))
	}
	apart, last := m.undoRows(whileItRan), undoFinal
	title := undoApart + ":"
	if len(files) == 0 {
		title, last = "", undoApart+". "+undoFinal
	}
	beside := m.besideRows(plan)
	if title == "" {
		apart = append(apart, beside...)
	} else {
		files = append(files, beside...)
	}
	closing := undoAskClean
	switch {
	case plan.UndoPaths.Empty():
		closing = undoPassOver
	case len(plan.InRepository) > 0 && len(plan.Conflicts) == 0:
		closing = undoStays
	case len(plan.NotCovered) > 0 && len(plan.Conflicts) == 0:
		closing = undoUncovered
	case session.AnyFolder(plan.Conflicts...):
		closing = undoAskFolder
	case len(plan.Conflicts) > 0:
		closing = "The files under Leave alone changed since the task. " + undoAsk
	}
	if session.AnyFolder(slices.Concat(plan.Restore, plan.Conflicts)...) {
		closing += " " + undoFolders
	}
	switch {
	case plan.CommitsUnknown:
		closing += " " + undoUnsure
	case plan.RepositoryMoved:
		closing += " " + undoCommits
	}
	m.commitReport(report{heading: "Undo", groups: [][]reportRow{head, files, apart}, titles: []string{"", "", title}, closing: closing + " " + undoCovers, last: last})
}

func (m *model) besideRows(plan session.UndoPlan) []reportRow {
	var rows []reportRow
	if len(plan.InRepository) > 0 {
		rows = append(rows, m.undoRow("Not covered", m.reveal(strings.Join(plan.InRepository, ", "))+undoInRepo, m.th.warning))
	}
	if len(plan.OtherSessions) > 0 {
		rows = append(rows, m.undoRow("Other session", strings.Join(plan.OtherSessions, ", ")+" worked in this folder meanwhile; what it changed is listed and goes back too", m.th.warning))
	}
	if plan.OtherSessionsErr != nil {
		reason := strings.ReplaceAll(plan.OtherSessionsErr.Error(), "\n", "; ")
		rows = append(rows, m.undoRow("Other session", "Zest couldn't tell whether another session worked in this folder meanwhile: "+m.sanitize(reason), m.th.warning))
	}
	if plan.BesideRunning {
		rows = append(rows, m.undoRow("Still running", m.reveal(plan.Running)+", left as it is", m.th.warning))
	}
	return rows
}

func (m *model) undoRows(paths session.UndoPaths) []reportRow {
	var rows []reportRow
	add := func(label string, names []string, style lipgloss.Style) {
		if len(names) > 0 {
			rows = append(rows, m.undoRow(label, m.reveal(strings.Join(names, ", ")), style))
		}
	}
	add("Restore", paths.Restore, m.th.plain)
	add("Remove", paths.Remove, m.th.plain)
	add("Bring back", paths.BringBack, m.th.plain)
	add("Leave alone", paths.Conflicts, m.th.warning)
	return rows
}

func (m *model) undoRow(label, value string, style lipgloss.Style) reportRow {
	return reportRow{cols: []span{{label, m.th.muted}}, value: []span{{value, style}}}
}

func (m *model) applyUndo(overwrite bool) tea.Cmd {
	plan := m.undoPlan
	m.undoPlan = nil
	if plan == nil {
		m.commitInfo([]span{{undoNoPlan, m.th.muted}})
		return nil
	}
	undoer, ctx, shown := m.session.Undoer, m.parent, *plan
	return m.startUndoing(hintUndoing, func() tea.Msg {
		rec, err := undoer.Undo(ctx, shown, overwrite)
		return undoneMsg{plan: shown, rec: rec, err: err}
	})
}

func (m *model) onUndone(msg undoneMsg) tea.Cmd {
	m.stopUndoing()
	if errors.Is(msg.err, session.ErrLeftAlone) {
		m.undoPlan = &msg.plan
		m.commitWrapped(span{"  ", m.th.plain}, msg.err.Error(), m.th.warning)
		return m.wakeIfDue()
	}
	m.showUndone(msg.plan.Target, msg.rec, msg.err)
	return m.wakeIfDue()
}

func (m *model) showUndone(target session.Undoable, rec session.UndoRecord, err error) {
	if err != nil && len(rec.Changed())+len(rec.Failed)+len(rec.Unchecked) == 0 {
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
	if len(rec.Unchecked) > 0 {
		details = append(details, span{"couldn't check: " + m.reveal(strings.Join(rec.Unchecked, ", ")), m.th.warning})
	}
	if len(rec.Left) > 0 {
		details = append(details, span{"left alone: " + m.reveal(strings.Join(rec.Left, ", ")), m.th.warning})
	}
	if len(rec.NotCovered) > 0 {
		details = append(details, span{"not covered, still changed: " + m.reveal(strings.Join(rec.NotCovered, ", ")), m.th.warning})
	}
	if err == nil && rec.NothingBack() {
		m.commitWrapped(span{"  ", m.th.plain}, "nothing of the task "+m.reveal(target.Named())+" went back; the next /undo offers the task before it", m.th.warning)
		for _, d := range details {
			m.commitWrapped(span{"  ", m.th.plain}, d.text, d.style)
		}
		return
	}
	if err == nil && rec.Finished() {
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

func clockUTC(t time.Time) string {
	return t.UTC().Format("15:04:05") + " UTC"
}
