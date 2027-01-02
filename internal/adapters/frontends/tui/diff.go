package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	hintDiff     = "`/diff` is reading the snapshots: wait for it"
	diffCovers   = "These are the files as the task found them and as it left them: what you changed while it ran shows too, what changed since doesn't."
	diffNotThere = "Files git ignores and files outside the project folder aren't covered."
	diffRunning  = "a background command it started; what that has changed since the task ended isn't shown yet"
)

type diffMsg struct {
	diff session.TaskDiff
	err  error
	use  string
}

func (m *model) diffCommand() tea.Cmd {
	if m.session.Undoer == nil {
		m.commitError("`/diff` isn't available in this session")
		return nil
	}
	undoer, ctx, use := m.session.Undoer, m.parent, m.takeUse()
	return m.startUndoing(hintDiff, func() tea.Msg {
		diff, err := undoer.LastDiff(ctx)
		return diffMsg{diff: diff, err: err, use: use}
	})
}

func (m *model) onDiff(msg diffMsg) tea.Cmd {
	m.stopUndoing()
	if msg.err != nil {
		m.commitNothingToDo(msg.err)
		return m.wakeIfDue()
	}
	m.countUse(msg.use)
	m.showDiff(msg.diff)
	return m.wakeIfDue()
}

func (m *model) showDiff(d session.TaskDiff) {
	head := []screen.Record{
		exactRow("Task", m.revealCut(d.Task.Line())),
		undoRow("Ran", value(screen.Plain, timeShown(d.Task.At, time.Now()))),
	}
	if d.StillRunning {
		head = append(head, undoRow("Still running", value(screen.Warning, diffRunning)))
	}
	if len(d.NotCovered) > 0 {
		head = append(head, undoRow("Not covered", exactly(screen.Warning, m.pathList(d.NotCovered))))
	}
	groups := []screen.ReportGroup{{Records: head}}
	for _, f := range d.Files {
		groups = append(groups, m.fileGroup(f))
	}
	groups = append(groups, screen.ReportGroup{Records: []screen.Record{{Text: details(diffCovers + " " + diffNotThere)}}})
	m.showReport(screen.Report{Note: agentdomain.CountOf(len(d.Files), "changed file", "changed files"), Groups: groups})
}

func (m *model) fileGroup(f session.FileDiff) screen.ReportGroup {
	return screen.ReportGroup{Title: m.revealLine(m.cfg.HideKeys(f.Path)), Note: fileChange(f), Changes: screen.Changes{Shown: true, Lines: f.Lines, Note: f.NoLines.String()}}
}

func fileChange(f session.FileDiff) string {
	var facts []string
	switch {
	case f.Change == session.FileCreated && f.After.Link:
		facts = append(facts, "new link")
	case f.Change == session.FileCreated && f.After.Executable():
		facts = append(facts, "new, executable")
	case f.Change == session.FileCreated:
		facts = append(facts, "new")
	case f.Change == session.FileDeleted && f.Before.Link:
		facts = append(facts, "deleted link")
	case f.Change == session.FileDeleted:
		facts = append(facts, "deleted")
	case f.Before.Link && f.After.Link:
		facts = append(facts, "changed link")
	case f.Before.Link:
		facts = append(facts, "a file now, a link before")
	case f.After.Link:
		facts = append(facts, "a link now, a file before")
	case f.NoLines != session.NoLinesChanged:
		facts = append(facts, "changed")
	}
	if f.ModeChanged() {
		facts = append(facts, fmt.Sprintf("permissions from %04o to %04o", f.Before.Mode, f.After.Mode))
	}
	if f.NoLines == session.NoLinesChanged && !f.ModeChanged() {
		facts = append(facts, "empty")
	}
	return strings.Join(facts, separator)
}
