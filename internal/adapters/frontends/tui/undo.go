package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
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
	undoKeeps     = "First, Zest moves each file it replaces or removes into this session's private folder and says where."
	undoFinal     = "This can't be undone."
	undoCommits   = "Commits and staged changes made since the task began stay as they are."
	undoUnsure    = "Zest couldn't tell whether commits or staged changes were made since the task began; any stay as they are."
	undoUncovered = "What is listed under Not covered stays as the task's edits left it. /undo yes undoes the rest."
	undoStays     = "What is listed under Not covered stays as it is. /undo yes undoes the rest."
	undoClosed    = " (open it and run /undo again to take back what is in it)"
	undoClosedAll = " (open them and run /undo again to take back what is in them)"
	undoPassOver  = "What is listed under Not covered stays as it is. /undo yes passes over this task, so the next /undo offers the task before it."
	undoUsage     = "usage: /undo, /undo yes or /undo overwrite"
	undoUnchanged = "nothing changed"
	undoLeftovers = "couldn't clear what a stopped undo left: "
	undoOldNames  = "a file that ends in -old is your version: put its folder back or open it and start Zest again, or rename the file yourself; any other is a copy you can delete"
	hintUndoing   = "/undo is working: wait for it"
	hintPutting   = "/undo is working; Ctrl+C stops it"
	hintForking   = "/fork is undoing tasks: wait for it"
	hintStopping  = "/undo is stopping: wait for it"
	progressFrom  = 500
	progressEvery = 100 * time.Millisecond
)

var errNoUndoPlan = errors.New("run /undo first to see what it changes")

var uncoveredReasons = []struct {
	reason session.UncoveredReason
	text   string
}{
	{session.InRepository, " (in a git repository now, where /undo writes nothing)"},
	{session.WasRepository, " (in a git repository before the task, so /undo has no copy)"},
	{session.OlderThanTask, " (older than the task, from where /undo keeps no copy, such as an ignored file or one outside the project)"},
	{session.ClosedByTask, " (couldn't be read when the task ended, so Zest can't tell what changed)"},
	{session.ClosedBefore, " (couldn't be read before the task, so /undo has no copy)"},
	{session.SameFile, " (another name of a file listed under Leave alone or Not covered)"},
}

type undoProgressMsg struct {
	done  int
	total int
	next  <-chan undoProgressMsg
}

func (p undoProgressMsg) hint(width int) string {
	const long, short = "/undo is working: %d of %d files; Ctrl+C stops it", "/undo: %d of %d; Ctrl+C stops it"
	if cellWidth(fmt.Sprintf(long, p.total, p.total)) > width {
		return fmt.Sprintf(short, p.done, p.total)
	}
	return fmt.Sprintf(long, p.done, p.total)
}

func waitUndoProgress(next <-chan undoProgressMsg) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-next
		if !ok {
			return nil
		}
		p.next = next
		return p
	}
}

func (m *model) onUndoProgress(p undoProgressMsg) tea.Cmd {
	if m.undoing != "" && m.stopUndo != nil {
		shown := m.hint == m.undoing
		m.undoing = p.hint(m.width - 2)
		if shown {
			m.hint, m.hintWarn = m.undoing, false
		}
	}
	return waitUndoProgress(p.next)
}

func (m *model) stopUndoWork() tea.Cmd {
	if m.stopUndo == nil {
		return m.setHint(m.undoing, true)
	}
	m.stopUndo()
	m.stopUndo, m.undoing = nil, hintStopping
	return m.setHint(m.undoing, false)
}

type undoPlannedMsg struct {
	plan session.UndoPlan
	err  error
	use  string
}

type undoneMsg struct {
	plan session.UndoPlan
	rec  session.UndoRecord
	err  error
	use  string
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
	undoer, ctx, use := m.session.Undoer, m.parent, m.takeUse()
	return m.startUndoing(hintUndoing, func() tea.Msg {
		plan, err := undoer.PlanUndo(ctx)
		return undoPlannedMsg{plan: plan, err: err, use: use}
	})
}

func (m *model) startUndoing(hint string, work tea.Cmd) tea.Cmd {
	m.undoing = hint
	return tea.Batch(work, m.setHint(hint, false))
}

type puttingBack struct {
	stop  context.CancelFunc
	taken atomic.Bool
	ended chan struct{}
}

func (m *model) startPuttingBack(hint string, work func(ctx context.Context) tea.Msg) tea.Cmd {
	ctx, stop := context.WithCancel(m.parent)
	p := &puttingBack{stop: stop, ended: make(chan struct{})}
	m.putting = p
	return m.startUndoing(hint, func() tea.Msg {
		if p.taken.Swap(true) {
			return nil
		}
		defer close(p.ended)
		defer stop()
		return work(ctx)
	})
}

func (p *puttingBack) finish(forced <-chan struct{}) {
	p.stop()
	if !p.taken.Swap(true) {
		return
	}
	select {
	case <-p.ended:
	case <-forced:
		waitFor(p.ended, shutdownGrace)
	}
}

func (m *model) stopUndoing() {
	if m.hint == m.undoing {
		m.clearHint()
	}
	m.undoing, m.stopUndo, m.putting = "", nil, nil
}

func (m *model) afterUndo() tea.Cmd {
	if m.quitAfterUndo {
		return m.quit(agentdomain.ExitInterrupted)
	}
	return m.wakeIfDue()
}

func (m *model) onUndoPlanned(msg undoPlannedMsg) tea.Cmd {
	m.stopUndoing()
	m.showUndoPlan(msg)
	return m.wakeIfDue()
}

func (m *model) showUndoPlan(msg undoPlannedMsg) {
	if msg.err != nil {
		m.commitNothingToDo(msg.err)
		return
	}
	m.countUse(msg.use)
	plan := msg.plan
	m.undoPlan = &plan
	a := plan.Target
	head := []reportRow{
		m.undoRow("Task", m.reveal(a.Line()), m.th.plain),
		m.undoRow("Ran", a.At.UTC().Format("2006-01-02 15:04:05 UTC"), m.th.plain),
	}
	for _, task := range plan.PassedOver {
		head = append(head, m.undoRow("Passed over", m.reveal(task)+": its files are as they were before it", m.th.warning))
	}
	byEdits, whileItRan := plan.ByEdits(), plan.WhileItRan()
	files := m.undoRows(byEdits)
	if len(plan.NotCovered) > 0 {
		files = append(files, m.undoRow("Not covered", m.pathList(plan.NotCovered), m.th.warning))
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
	case len(plan.Uncovered) > 0 && len(plan.Conflicts) == 0:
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
	closing += " " + undoCovers
	if plan.ReplacesFiles() {
		closing += " " + undoKeeps
	}
	m.commitReport(report{heading: "Undo", groups: [][]reportRow{head, files, apart}, titles: []string{"", "", title}, closing: closing, last: last})
}

func (m *model) besideRows(plan session.UndoPlan) []reportRow {
	var rows []reportRow
	if len(plan.Closed) > 0 {
		advice := undoClosed
		if len(plan.Closed) > 1 {
			advice = undoClosedAll
		}
		rows = append(rows, m.undoRow("Closed now", m.pathList(plan.Closed)+advice, m.th.warning))
	}
	for _, u := range uncoveredReasons {
		if names := plan.UncoveredFor(u.reason); len(names) > 0 {
			rows = append(rows, m.undoRow("Not covered", m.pathList(names)+u.text, m.th.warning))
		}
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

func (m *model) pathList(names []string) string {
	return m.reveal(m.cfg.HideKeys(strings.Join(session.Shorten(names), ", ")))
}

func (m *model) undoRows(paths session.UndoPaths) []reportRow {
	var rows []reportRow
	add := func(label string, names []string, style lipgloss.Style) {
		if len(names) > 0 {
			rows = append(rows, m.undoRow(label, m.pathList(names), style))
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
		m.commitNothingToDo(errNoUndoPlan)
		return nil
	}
	undoer, shown, use := m.session.Undoer, *plan, m.takeUse()
	progress := make(chan undoProgressMsg, 1)
	var told time.Time
	tell := func(done, total int) {
		if total < progressFrom || time.Since(told) < progressEvery {
			return
		}
		told = time.Now()
		select {
		case progress <- undoProgressMsg{done: done, total: total}:
		default:
		}
	}
	work := m.startPuttingBack(hintPutting, func(ctx context.Context) tea.Msg {
		defer close(progress)
		rec, err := undoer.Undo(ctx, shown, overwrite, tell)
		return undoneMsg{plan: shown, rec: rec, err: err, use: use}
	})
	m.stopUndo = m.putting.stop
	return tea.Batch(work, waitUndoProgress(progress))
}

func isLeftAlone(err error) bool {
	_, ok := errors.AsType[*session.LeftAloneError](err)
	return ok
}

func (m *model) onUndone(msg undoneMsg) tea.Cmd {
	m.stopUndoing()
	if isLeftAlone(msg.err) {
		m.undoPlan = &msg.plan
		m.commitWrapped(span{"  ", m.th.plain}, msg.err.Error(), m.th.warning)
		return m.afterUndo()
	}
	m.counted(msg.use, func() { m.showUndone(msg.plan.Target, msg.rec, msg.err) })
	return m.afterUndo()
}

func (m *model) showUndone(target session.Undoable, rec session.UndoRecord, err error) {
	if err != nil && len(rec.Changed())+len(rec.Failed)+len(rec.Unchecked)+len(rec.NotCleared)+rec.Kept.Count == 0 {
		m.commitFailure(err, undoUnchanged)
		return
	}
	var details []span
	if paths := rec.Changed(); len(paths) > 0 {
		details = append(details, span{"back as before: " + m.pathList(paths), m.th.muted})
	}
	if len(rec.Failed) > 0 {
		details = append(details, span{"still not as before: " + m.pathList(rec.Failed), m.th.warning})
	}
	if len(rec.Unchecked) > 0 {
		details = append(details, span{"couldn't check: " + m.pathList(rec.Unchecked), m.th.warning})
	}
	if len(rec.Left) > 0 {
		details = append(details, span{"left alone: " + m.pathList(rec.Left), m.th.warning})
	}
	if len(rec.NotCovered) > 0 {
		details = append(details, span{"not covered, left as it is: " + m.pathList(rec.NotCovered), m.th.warning})
	}
	if len(rec.NotCleared) > 0 {
		details = append(details, span{undoLeftovers + m.pathList(rec.NotCleared), m.th.warning}, span{undoOldNames, m.th.muted})
	}
	for _, line := range session.KeptLines([]session.KeptFiles{rec.Kept}, rec.KeptEarlier) {
		details = append(details, span{m.reveal(line), m.th.muted})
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
	text := "the undo of the task " + m.reveal(target.Named()) + session.UndoState(err)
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
