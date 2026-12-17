package tui

import (
	"context"
	"errors"
	"io/fs"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	forkUsage = "usage: /fork, /fork <n>, /fork <n> undo or /fork <n> keep, with n a prompt's number in the /fork list"
	forkKeep  = "keep"
	forkUndo  = "undo"
)

type forkOpening struct {
	point     session.ForkPoint
	autopilot bool
	model     string
	from      string
	undone    []string
	left      []string
	cant      string
	keptFiles bool
}

func (m *model) forkPoints() ([]session.ForkPoint, bool) {
	loaded, err := m.sessions.Transcript(m.session.Info.ID)
	if errors.Is(err, fs.ErrNotExist) {
		m.commitInfo([]span{{session.ErrNoForkPoint.Error(), m.th.muted}})
		return nil, false
	}
	if err != nil {
		m.commitError("couldn't read this session's prompts: " + m.sanitize(err.Error()))
		return nil, false
	}
	points := session.ForkPoints(loaded.Entries, func(s string) string { return s })
	if len(points) == 0 {
		m.commitInfo([]span{{session.ErrNoForkPoint.Error(), m.th.muted}})
		return nil, false
	}
	return points, true
}

func (m *model) forkCommand(args []string) tea.Cmd {
	if len(args) == 0 {
		m.openPicker(settingFork)
		return nil
	}
	if len(args) > 2 || (len(args) == 2 && args[1] != forkKeep && args[1] != forkUndo) {
		m.commitUsage(forkUsage)
		return nil
	}
	points, ok := m.forkPoints()
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > len(points) {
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
	notice := ""
	if mode == forkUndo && len(after) > 0 {
		var err error
		if notice, err = m.undoSince(point, f); err != nil {
			m.commitFailure(err, "nothing was forked")
			return nil
		}
	}
	sessions := m.sessions
	cmd := m.openSession(openFork, f.from, func(ctx context.Context) (Session, error) {
		return sessions.Fork(ctx, f.from, point.Seq, notice)
	})
	m.opening.fork = f
	return cmd
}

func (m *model) forkConfirm(point session.ForkPoint, after []session.Undoable) {
	n := strconv.Itoa(point.N)
	rows := []reportRow{m.undoRow("From", strconv.Itoa(point.N)+" · "+m.sanitize(point.FirstLine()), m.th.plain)}
	var changes []reportRow
	for _, u := range after {
		changes = append(changes, m.undoRow("Changed files", m.reveal(m.undoAction(u.Action))+" at "+u.At.Local().Format("15:04:05"), m.th.plain))
	}
	closing := "Forking starts a new session from before this prompt and leaves this one as it is. /fork " + n + " undo also undoes the file changes made after it, newest first, leaving alone files changed since; /fork " + n + " keep leaves the files as they are."
	m.commitReport(report{heading: "Fork", groups: [][]reportRow{rows, changes}, closing: closing})
}

func (m *model) undoSince(point session.ForkPoint, f *forkOpening) (string, error) {
	var notices []string
	for {
		plan, err := m.session.Undoer.PlanUndo(m.parent)
		if errors.Is(err, session.ErrNothingToUndo) {
			break
		}
		if cant, ok := errors.AsType[*session.CantUndoError](err); ok {
			if !cant.Target.At.Before(point.Time) {
				f.cant = m.reveal(m.undoAction(cant.Target.Action)) + ": " + m.sanitize(cant.Reason)
			}
			break
		}
		if err != nil {
			return "", err
		}
		if plan.Target.At.Before(point.Time) {
			break
		}
		rec, err := m.session.Undoer.Undo(m.parent, plan, false)
		if err != nil {
			return "", err
		}
		if len(rec.Failed) > 0 {
			return "", errors.New("undo didn't finish: these files are still not as they were before the action: " + strings.Join(rec.Failed, ", "))
		}
		f.undone = append(f.undone, rec.Changed()...)
		f.left = append(f.left, rec.Left...)
		notices = append(notices, session.UndoNotice(plan.Target.Action, rec))
	}
	return strings.Join(notices, "\n\n"), nil
}

func (m *model) forkOpened(s Session, f *forkOpening) {
	if f.model != "" && f.model != s.Info.Model && s.Model != nil {
		if err := s.Model.SetModel(m.parent, f.model); err != nil {
			m.commitWarning("couldn't keep model " + m.reveal(f.model) + " in the forked session: " + m.sanitize(err.Error()))
		} else {
			m.session.Info.Model = f.model
		}
	}
	m.keepSessionOnly()
	if f.autopilot && s.Autopilot != nil {
		if err := s.Autopilot.SetAutopilot(m.parent, true); err != nil {
			m.commitWarning("couldn't keep autopilot on in the forked session: " + m.sanitize(err.Error()))
		} else {
			m.autopilotOn = true
		}
	}
	m.commitDone([]span{{"forked session ", m.th.muted}, {m.reveal(s.Info.ID), m.th.accent}, {" from prompt " + strconv.Itoa(f.point.N) + " of ", m.th.muted}, {m.reveal(f.from), m.th.plain}})
	if len(f.undone) > 0 {
		m.commitInfo([]span{{"undid the file changes after it: " + m.reveal(strings.Join(f.undone, ", ")), m.th.muted}})
	}
	if len(f.left) > 0 {
		m.commitInfo([]span{{"left alone, changed since: " + m.reveal(strings.Join(f.left, ", ")), m.th.warning}})
	}
	if f.cant != "" {
		m.commitWrapped(span{"  ", m.th.plain}, "can't be undone: "+f.cant, m.th.warning)
	}
	if f.keptFiles {
		m.commitInfo([]span{{"the files stay as they are", m.th.muted}})
	}
	m.setInput(f.point.Text)
}
