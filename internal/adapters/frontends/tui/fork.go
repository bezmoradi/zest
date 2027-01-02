package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	forkUsage = "usage: `/fork`, `/fork <n>`, `/fork <n> undo` or `/fork <n> keep`, with n a prompt's number in the `/fork` list"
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
	undoOff   error
}

func (m *model) forkPoints() ([]session.ForkPoint, bool) {
	loaded, err := m.sessions.Transcript(m.session.Info.ID)
	if errors.Is(err, fs.ErrNotExist) {
		m.commitNothingToDo(session.ErrNoForkPoint)
		return nil, false
	}
	if err != nil {
		m.commitError("couldn't read this session's prompts: " + m.errorText(err))
		return nil, false
	}
	points := session.ForkPoints(loaded.Entries, instructions.StripBlocks)
	if len(points) == 0 {
		m.commitNothingToDo(session.ErrNoForkPoint)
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
		m.commitError(forkUsage)
		return nil
	}
	points, ok := m.forkPoints()
	if !ok {
		return nil
	}
	if n < 1 || n > len(points) {
		m.commitError("there is no prompt " + m.sanitize(args[0]) + " to fork from: `/fork` lists prompts 1 to " + strconv.Itoa(len(points)))
		return nil
	}
	point := points[n-1]
	mode := ""
	if len(args) == 2 {
		mode = args[1]
	}
	var after []session.Undoable
	var off error
	if m.session.Undoer != nil {
		off = m.session.Undoer.UndoOff()
	}
	switch {
	case off != nil && mode == forkUndo:
		m.commitFailure(off, "nothing was forked")
		return nil
	case off == nil && m.session.Undoer != nil:
		after = m.session.Undoer.Since(point.Time)
	}
	if mode == "" && len(after) > 0 {
		m.forkConfirm(point, after)
		return nil
	}
	f := &forkOpening{point: point, from: m.session.Info.ID, model: m.session.Info.Model, autopilot: m.autopilotOn, undoOff: off, keptFiles: len(after) > 0 && mode == forkKeep}
	if mode == forkUndo && len(after) > 0 {
		undoer, use := m.session.Undoer, m.takeUse()
		return m.startPuttingBack(hintForking, func(ctx context.Context) tea.Msg {
			done, err := undoer.UndoSince(ctx, point.Time)
			return forkUndoneMsg{fork: f, done: done, err: err, use: use}
		})
	}
	return m.openFork(f, "")
}

type forkUndoneMsg struct {
	fork *forkOpening
	done session.UndoneSince
	err  error
	use  string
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
		f.cant = m.revealCut(done.Blocked.Target.Named()) + ": " + m.outside().holding(done.Blocked.Own, done.Blocked.Reason)
	}
	m.using = msg.use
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
	rows := []screen.Record{exactRow("From", strconv.Itoa(point.N)+" · "+m.prose(point.FirstLine()))}
	var changes []screen.Record
	for _, u := range after {
		changes = append(changes, exactRow("Task", m.revealCut(u.Line())+" · "+timeShown(u.At, time.Now())))
	}
	closing := fmt.Sprintf("Forking starts a new session from before this prompt and leaves this one as it is. `/fork %[1]s undo` also undoes the file changes made after it, newest first, leaving alone files changed since; it takes back every file that changed while those tasks ran, so some may be your own, and it can't be undone. `/fork %[1]s keep` leaves the files as they are. What the undo replaces or removes is kept in this session's private folder.", n)
	m.showReport(screen.Report{Groups: []screen.ReportGroup{{Records: rows}, {Records: changes}}, Closing: closing, Safety: true})
}

func (m *model) showForkUndoFailure(done session.UndoneSince, err error) {
	m.commitError(m.errorText(err))
	if len(done.Changed) > 0 {
		m.commitNote("undid the file changes after it: "+m.pathList(done.Changed), asDetail)
	}
	if len(done.Failed) > 0 {
		m.commitNote("still not as before: "+m.pathList(done.Failed), asWarning)
	}
	if len(done.Unchecked) > 0 {
		m.commitNote("couldn't check: "+m.pathList(done.Unchecked), asWarning)
	}
	if len(done.Left) > 0 {
		m.commitNote("left alone, changed since: "+m.pathList(done.Left), asWarning)
	}
	if len(done.NotCovered) > 0 {
		m.commitNote("not covered, left as it is: "+m.pathList(done.NotCovered), asWarning)
	}
	if len(done.NotCleared) > 0 {
		m.commitNote(undoLeftovers+m.pathList(done.NotCleared), asWarning)
		m.commitNote(undoOldNames, asDetail)
	}
	for _, line := range session.KeptLines(done.Kept, done.KeptEarlier) {
		m.commitNote(m.reveal(line), asDetail)
	}
	m.commitNote("nothing was forked", asDetail)
}

func (m *model) forkOpened(s Session, f *forkOpening) tea.Cmd {
	if f.model != "" && f.model != s.Info.Model && s.Model != nil {
		if err := s.Model.SetModel(m.parent, f.model); err != nil {
			m.commitWarning("couldn't keep model " + m.reveal(f.model) + " in the forked session: " + m.errorText(err))
		} else {
			m.session.Info.Model = f.model
		}
	}
	m.keepSessionOnly()
	if s.Autopilot != nil && f.autopilot != m.autopilotOn {
		if err := s.Autopilot.SetAutopilot(m.parent, f.autopilot); err != nil {
			m.commitWarning("couldn't keep autopilot " + onOff(f.autopilot) + " in the forked session: " + m.errorText(err))
		}
		m.autopilotOn = s.Autopilot.Autopilot()
	}
	m.commitDone([]cell{{"forked session ", asDetail}, {m.reveal(s.Info.ID), asActive}, {" from prompt " + strconv.Itoa(f.point.N) + " of ", asDetail}, {m.reveal(f.from), asValue}})
	if len(f.undone) > 0 {
		m.commitNote("undid the file changes after it: "+m.pathList(f.undone), asDetail)
	}
	if len(f.left) > 0 {
		m.commitNote("left alone, changed since: "+m.pathList(f.left), asWarning)
	}
	if len(f.uncovered) > 0 {
		m.commitNote("not covered, left as it is: "+m.pathList(f.uncovered), asWarning)
	}
	if len(f.leftovers) > 0 {
		m.commitNote(undoLeftovers+m.pathList(f.leftovers), asWarning)
		m.commitNote(undoOldNames, asDetail)
	}
	for _, line := range f.kept {
		m.commitNote(m.reveal(line), asDetail)
	}
	if f.cant != "" {
		m.commitNote("can't be undone: "+f.cant, asWarning)
	}
	switch {
	case f.undoOff != nil:
		m.commitNote("the files stay as they are: "+m.errorText(f.undoOff), asDetail)
	case f.keptFiles:
		m.commitNote("the files stay as they are", asDetail)
	}
	m.commitNote("the forked session will be saved once you send a prompt", asDetail)
	flushed := m.flushTyped()
	m.leaveCommand()
	m.putDraftAway()
	m.emptyInput()
	chips, others := m.labelledImages(f.point.Text, f.point.Images)
	m.pastes = chips
	unlabeled := m.numberImages(others, m.nextImageNumber(f.point.Text))
	return tea.Batch(flushed, m.lookUpPictures([]pictureLookup{{text: f.point.Text, unlabeled: unlabeled}}, func(found []stillNamed) tea.Cmd {
		m.warnHiddenEarlier(f.point.Text)
		m.setRecalled(m.asMessage(m.withGone(f.point.Text, unlabeled, found[0].gone)), found[0].paths, unlabeled)
		return nil
	}))
}
