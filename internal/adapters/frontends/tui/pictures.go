package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	slowPictures     = 300 * time.Millisecond
	hintSlowPictures = "reading the image; Ctrl+C stops it"
)

type picturesMsg struct {
	job  int
	then func() tea.Cmd
}

type slowPicturesMsg struct {
	job int
}

type afterOpenMsg string

type heldMsg struct {
	msg tea.Msg
	at  time.Time
}

type pictures struct {
	found []conversation.Prepared
	err   error
}

type stillNamed struct {
	paths []string
	gone  []int
}

type pictureLookup struct {
	text      string
	unlabeled []pastedText
}

func (m *model) offLoop(stop func(), work func() func() tea.Cmd) tea.Cmd {
	m.pictureJobs++
	job := m.pictureJobs
	m.pictures, m.stopPictures = job, stop
	return tea.Batch(
		func() tea.Msg { return picturesMsg{job: job, then: work()} },
		tea.Tick(slowPictures, func(time.Time) tea.Msg { return slowPicturesMsg{job: job} }),
	)
}

func (m *model) onPictures(msg picturesMsg) tea.Cmd {
	if msg.job != m.pictures {
		return nil
	}
	m.forgetPictures()
	if m.quitting {
		return nil
	}
	return msg.then()
}

func (m *model) onSlowPictures(msg slowPicturesMsg) tea.Cmd {
	if msg.job != m.pictures || m.stopPictures == nil || m.quitting {
		return nil
	}
	return m.setHint(hintSlowPictures, false)
}

func (m *model) forgetPictures() {
	m.pictures, m.stopPictures = 0, nil
	if m.hint == hintSlowPictures {
		m.clearHint()
	}
}

func (m *model) hold(msg tea.Msg) bool {
	if m.pictures == 0 || m.quitting || m.quitAfterRun {
		return false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.approval != nil {
			return false
		}
		if stop := m.stopPictures; stop != nil && msg.Keystroke() == "ctrl+c" {
			m.forgetPictures()
			stop()
			m.held = slices.DeleteFunc(m.held, func(h heldMsg) bool { return typedByUser(h.msg) })
			return true
		}
	case tea.PasteMsg:
		if m.approval != nil {
			return false
		}
	case clipboardMsg, runDoneMsg, compactDoneMsg, reviewDoneMsg, sessionMsg, watchReadyMsg:
	default:
		return false
	}
	m.held = append(m.held, heldMsg{msg: msg, at: m.arrived})
	return true
}

func typedByUser(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, afterOpenMsg:
		return true
	}
	return false
}

func (m *model) releaseHeld() []tea.Cmd {
	var cmds []tea.Cmd
	for m.pictures == 0 {
		next := slices.IndexFunc(m.held, func(h heldMsg) bool { return m.approval == nil || !typedByUser(h.msg) })
		if next < 0 {
			break
		}
		h := m.held[next]
		m.held = slices.Delete(m.held, next, next+1)
		m.arrived = h.at
		cmds = append(cmds, m.update(h.msg))
	}
	return cmds
}

func (m *model) readPictures(paths []string, stop func(), then func(pictures) tea.Cmd) tea.Cmd {
	if len(paths) == 0 {
		return then(pictures{})
	}
	attach := m.cfg.Attach
	return m.offLoop(stop, func() func() tea.Cmd {
		found, err := attach.Named(paths)
		return func() tea.Cmd { return then(pictures{found: found, err: err}) }
	})
}

func (m *model) promptPaths(text string) []string {
	paths := agentdomain.PromptImagePaths(text)
	if !m.showsPastPrompt() {
		return paths
	}
	return slices.DeleteFunc(paths, func(path string) bool { return !slices.Contains(m.recalledPaths, path) })
}

func (m *model) lookUpPictures(lookups []pictureLookup, then func([]stillNamed) tea.Cmd) tea.Cmd {
	images := make([][]conversation.Image, len(lookups))
	found := make([]stillNamed, len(lookups))
	reads := false
	for i, l := range lookups {
		for at, chip := range l.unlabeled {
			images[i] = append(images[i], *chip.image)
			found[i].gone = append(found[i].gone, at)
		}
		reads = reads || (len(images[i]) > 0 && len(agentdomain.PromptImagePaths(l.text)) > 0)
	}
	if !reads {
		return then(found)
	}
	attach := m.cfg.Attach
	return m.offLoop(nil, func() func() tea.Cmd {
		for i, l := range lookups {
			if len(images[i]) > 0 {
				found[i].paths, found[i].gone = attach.StillNamed(l.text, images[i])
			}
		}
		return func() tea.Cmd { return then(found) }
	})
}
