package tui

import (
	"context"
	"errors"
	"io/fs"
	"strconv"

	tea "charm.land/bubbletea/v2"

	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	forkUsage = "usage: /fork, /fork <n>, /fork <n> undo or /fork <n> keep, with n a prompt's number in the /fork list"
	forkKeep  = "keep"
	forkUndo  = "undo"
)

var errClosing = errors.New("the fork stopped because Zest is closing")

type forkOpening struct {
	point     session.ForkPoint
	autopilot bool
	model     string
	from      string
	undone    []string
	left      []string
	uncovered []string
	leftovers []string
	kept      []string
	cant      string
	keptFiles bool
}

func (m *model) forkPoints() ([]session.ForkPoint, bool) {
	loaded, err := m.sessions.Transcript(m.session.Info.ID)
	if errors.Is(err, fs.ErrNotExist) {
		m.commitWrapped(span{"  ", m.th.plain}, session.ErrNoForkPoint.Error(), m.th.muted)
		return nil, false
	}
	if err != nil {
		m.commitError("couldn't read this session's prompts: " + m.sanitize(err.Error()))
		return nil, false
	}
	points := session.ForkPoints(loaded.Entries, instructions.StripBlocks)
	if len(points) == 0 {
		m.commitWrapped(span{"  ", m.th.plain}, session.ErrNoForkPoint.Error(), m.th.muted)
		return nil, false
	}
	return points, true
}

func (m *model) forkCommand(args []string) tea.Cmd {
	if len(args) == 0 {
		m.openPicker(settingFork)
		return nil
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || len(args) > 2 || (len(args) == 2 && args[1] != forkKeep && args[1] != forkUndo) {
		m.commitUsage(forkUsage)
		return nil
	}
	points, ok := m.forkPoints()
	if !ok {
		return nil
	}
	if n < 1 || n > len(points) {
		m.commitUsage("there is no prompt " + m.sanitize(args[0]) + " to fork from: /fork lists prompts 1 to " + strconv.Itoa(len(points)))
		return nil
	}
	point := points[n-1]
	mode := ""
	if len(args) == 2 {
		mode = args[1]
	}
	var after []session.Undoable
	if m.session.Undoer != nil {
		after = m.session.Undoer.Since(point.Time)
	}
	if mode == "" && len(after) > 0 {
		m.forkConfirm(point, after)
		return nil
	}
	f := &forkOpening{point: point, from: m.session.Info.ID, model: m.session.Info.Model, autopilot: m.autopilotOn, keptFiles: len(after) > 0 && mode == forkKeep}
	if mode == forkUndo && len(after) > 0 {
		undoer := m.session.Undoer
		return m.startPuttingBack(hintForking, func(ctx context.Context) tea.Msg {
			done, err := undoer.UndoSince(ctx, point.Time)
			return forkUndoneMsg{fork: f, done: done, err: err}
		})
	}
	return m.openFork(f, "")
}

type forkUndoneMsg struct {
	fork *forkOpening
	done session.UndoneSince
	err  error
}

func (m *model) onForkUndone(msg forkUndoneMsg) tea.Cmd {
	m.stopUndoing()
	f, done := msg.fork, msg.done
	if msg.err != nil {
		m.showForkUndoFailure(done, msg.err)
		return m.afterUndo()
	}
	if m.quitAfterUndo {
		m.showForkUndoFailure(done, errClosing)
		return m.afterUndo()
	}
	f.undone, f.left, f.uncovered, f.leftovers, f.kept = done.Changed, done.Left, done.NotCovered, done.NotCleared, session.KeptLines(done.Kept, done.KeptEarlier)
	if done.Blocked != nil {
		f.cant = m.reveal(done.Blocked.Target.Named()) + ": " + m.sanitize(done.Blocked.Reason)
	}
	return m.openFork(f, m.cfg.HideKeys(done.ForkNotice()))
}

func (m *model) openFork(f *forkOpening, notice string) tea.Cmd {
	sessions, seq := m.sessions, f.point.Seq
	cmd := m.openSession(openFork, f.from, func(ctx context.Context) (Session, error) {
		return sessions.Fork(ctx, f.from, seq, notice)
	})
	m.opening.fork = f
	return cmd
}

func (m *model) forkConfirm(point session.ForkPoint, after []session.Undoable) {
	n := strconv.Itoa(point.N)
	rows := []reportRow{m.undoRow("From", strconv.Itoa(point.N)+" · "+m.sanitize(point.FirstLine()), m.th.plain)}
	var changes []reportRow
	for _, u := range after {
		changes = append(changes, m.undoRow("Task", m.reveal(u.Line())+" · "+clockUTC(u.At), m.th.plain))
	}
	closing := "Forking starts a new session from before this prompt and leaves this one as it is. /fork " + n + " undo also undoes the file changes made after it, newest first, leaving alone files changed since; it takes back every file that changed while those tasks ran, so some may be your own, and it can't be undone. /fork " + n + " keep leaves the files as they are. What the undo replaces or removes is kept in this session's private folder."
	m.commitReport(report{heading: "Fork", groups: [][]reportRow{rows, changes}, closing: closing})
}

func (m *model) showForkUndoFailure(done session.UndoneSince, err error) {
	m.commitWrapped(span{glyphError + " ", m.th.danger.Bold(true)}, m.sanitize(err.Error()), m.th.danger)
	if len(done.Changed) > 0 {
		m.commitWrapped(span{"  ", m.th.plain}, "undid the file changes after it: "+m.pathList(done.Changed), m.th.muted)
	}
	if len(done.Failed) > 0 {
		m.commitWrapped(span{"  ", m.th.plain}, "still not as before: "+m.pathList(done.Failed), m.th.warning)
	}
	if len(done.Unchecked) > 0 {
		m.commitWrapped(span{"  ", m.th.plain}, "couldn't check: "+m.pathList(done.Unchecked), m.th.warning)
	}
	if len(done.Left) > 0 {
		m.commitWrapped(span{"  ", m.th.plain}, "left alone, changed since: "+m.pathList(done.Left), m.th.warning)
	}
	if len(done.NotCovered) > 0 {
		m.commitWrapped(span{"  ", m.th.plain}, "not covered, left as it is: "+m.pathList(done.NotCovered), m.th.warning)
	}
	if len(done.NotCleared) > 0 {
		m.commitWrapped(span{"  ", m.th.plain}, undoLeftovers+m.pathList(done.NotCleared), m.th.warning)
		m.commitWrapped(span{"  ", m.th.plain}, undoOldNames, m.th.muted)
	}
	for _, line := range session.KeptLines(done.Kept, done.KeptEarlier) {
		m.commitWrapped(span{"  ", m.th.plain}, m.reveal(line), m.th.muted)
	}
	m.commitWrapped(span{"  ", m.th.plain}, "nothing was forked", m.th.muted)
}

func (m *model) forkOpened(s Session, f *forkOpening) tea.Cmd {
	if f.model != "" && f.model != s.Info.Model && s.Model != nil {
		if err := s.Model.SetModel(m.parent, f.model); err != nil {
			m.commitWarning("couldn't keep model " + m.reveal(f.model) + " in the forked session: " + m.sanitize(err.Error()))
		} else {
			m.session.Info.Model = f.model
		}
	}
	m.keepSessionOnly()
	if s.Autopilot != nil && f.autopilot != m.autopilotOn {
		if err := s.Autopilot.SetAutopilot(m.parent, f.autopilot); err != nil {
			m.commitWarning("couldn't keep autopilot " + onOff(f.autopilot) + " in the forked session: " + m.sanitize(err.Error()))
		}
		m.autopilotOn = s.Autopilot.Autopilot()
	}
	m.commitDone([]span{{"forked session ", m.th.muted}, {m.reveal(s.Info.ID), m.th.accent}, {" from prompt " + strconv.Itoa(f.point.N) + " of ", m.th.muted}, {m.reveal(f.from), m.th.plain}})
	if len(f.undone) > 0 {
		m.commitInfo([]span{{"undid the file changes after it: " + m.pathList(f.undone), m.th.muted}})
	}
	if len(f.left) > 0 {
		m.commitInfo([]span{{"left alone, changed since: " + m.pathList(f.left), m.th.warning}})
	}
	if len(f.uncovered) > 0 {
		m.commitInfo([]span{{"not covered, left as it is: " + m.pathList(f.uncovered), m.th.warning}})
	}
	if len(f.leftovers) > 0 {
		m.commitInfo([]span{{undoLeftovers + m.pathList(f.leftovers), m.th.warning}})
		m.commitInfo([]span{{undoOldNames, m.th.muted}})
	}
	for _, line := range f.kept {
		m.commitInfo([]span{{m.reveal(line), m.th.muted}})
	}
	if f.cant != "" {
		m.commitWrapped(span{"  ", m.th.plain}, "can't be undone: "+f.cant, m.th.warning)
	}
	if f.keptFiles {
		m.commitInfo([]span{{"the files stay as they are", m.th.muted}})
	}
	m.commitInfo([]span{{"the forked session is saved with its first prompt", m.th.muted}})
	flushed := m.flushTyped()
	m.leaveCommand()
	m.putDraftAway()
	m.emptyInput()
	chips, others := m.labelledImages(f.point.Text, f.point.Images)
	m.pastes = chips
	unlabeled := m.numberImages(others, m.nextImageNumber(f.point.Text))
	return tea.Batch(flushed, m.lookUpPictures([]pictureLookup{{text: f.point.Text, unlabeled: unlabeled}}, func(found []stillNamed) tea.Cmd {
		m.setRecalled(m.asMessage(m.withGone(f.point.Text, unlabeled, found[0].gone)), found[0].paths, unlabeled)
		return nil
	}))
}
