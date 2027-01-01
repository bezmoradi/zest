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

type afterOpenMsg struct{ open *openingSession }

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

type pictureJob struct {
	stop func() tea.Cmd
	work func() func() tea.Cmd
	text string
}

type pictureLookup struct {
	text      string
	unlabeled []pastedText
}

func (l pictureLookup) images() ([]conversation.Image, stillNamed) {
	images := make([]conversation.Image, 0, len(l.unlabeled))
	allGone := stillNamed{gone: make([]int, 0, len(l.unlabeled))}
	for at, chip := range l.unlabeled {
		images = append(images, *chip.image)
		allGone.gone = append(allGone.gone, at)
	}
	return images, allGone
}

func (m *model) offLoop(reading pictureJob) tea.Cmd {
	if m.pictures != 0 {
		m.morePictures = append(m.morePictures, reading)
		return nil
	}
	m.pictureJobs++
	job := m.pictureJobs
	m.pictures, m.reading, m.slowPictures = job, reading, false
	return tea.Batch(
		func() tea.Msg { return picturesMsg{job: job, then: reading.work()} },
		tea.Tick(slowPictures, func(time.Time) tea.Msg { return slowPicturesMsg{job: job} }),
	)
}

func (m *model) onPictures(msg picturesMsg) tea.Cmd {
	if msg.job != m.pictures || m.quitting {
		return nil
	}
	m.forgetPictures()
	done := msg.then()
	if m.pictures != 0 || len(m.morePictures) == 0 {
		return done
	}
	next := m.morePictures[0]
	m.morePictures = m.morePictures[1:]
	return tea.Batch(done, m.offLoop(next))
}

func (m *model) takePictureJobs() []pictureJob {
	jobs := append([]pictureJob{m.reading}, m.morePictures...)
	m.morePictures = nil
	m.forgetPictures()
	return jobs
}

func (m *model) onSlowPictures(msg slowPicturesMsg) {
	if msg.job == m.pictures && !m.quitting {
		m.slowPictures = true
		m.hintGen++
		m.hint, m.hintWarn = hintSlowPictures, false
	}
}

func (m *model) standingHint() string {
	if m.slowPictures {
		return hintSlowPictures
	}
	return m.undoing
}

func (m *model) forgetPictures() {
	m.pictures, m.reading, m.slowPictures = 0, pictureJob{}, false
	if m.hint == hintSlowPictures {
		m.clearHint()
	}
}

func (m *model) hold(msg tea.Msg) (tea.Cmd, bool) {
	if m.takesKey() && asksUser(msg) {
		if !m.runAsks() {
			m.notify(notifyApproval)
		}
		m.keepHeld(msg)
		return nil, true
	}
	if m.panelBusy() && !m.quitting && m.pictures == 0 {
		return nil, m.holdForPanel(msg)
	}
	if m.pictures == 0 || m.quitting || m.quitAfterRun {
		return nil, false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.approval != nil {
			return nil, false
		}
		if strokeOf(msg) == "ctrl+c" {
			m.held = slices.DeleteFunc(m.held, func(h heldMsg) bool { return typedByUser(h.msg) })
			var stopped []tea.Cmd
			for _, job := range m.takePictureJobs() {
				stopped = append(stopped, job.stop())
			}
			return tea.Batch(stopped...), true
		}
	case tea.PasteMsg:
		if m.approval != nil {
			return nil, false
		}
	case clipboardMsg, runDoneMsg, compactDoneMsg, reviewDoneMsg, agentDoneMsg, ownCommandDoneMsg, sessionMsg, watchReadyMsg:
	default:
		return nil, false
	}
	m.keepHeld(msg)
	return nil, true
}

func (m *model) keepHeld(msg tea.Msg) {
	at := len(m.held)
	if m.replaying {
		at = m.reheld
		m.reheld++
	}
	m.held = slices.Insert(m.held, at, heldMsg{msg: msg, at: m.arrived})
}

func (m *model) holdForPanel(msg tea.Msg) bool {
	if m.approval != nil || !typedByUser(msg) {
		return false
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && (strokeOf(k) == "esc" || strokeOf(k) == "ctrl+c") {
		m.held = slices.DeleteFunc(m.held, func(h heldMsg) bool { return typedByUser(h.msg) })
		return false
	}
	m.keepHeld(msg)
	return true
}

func typedByUser(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, afterOpenMsg:
		return true
	}
	return false
}

func (m *model) takesKey() bool {
	return m.keyFieldOpen() && !m.quitting && !m.quitAfterRun
}

func asksUser(msg tea.Msg) bool {
	switch msg.(type) {
	case approvalMsg, approvalGoneMsg, questionMsg, questionGoneMsg:
		return true
	}
	return false
}

func (m *model) runAsks() bool {
	return slices.ContainsFunc(m.held, func(h heldMsg) bool { return asksUser(h.msg) })
}

func (m *model) releasable(h heldMsg) bool {
	if typedByUser(h.msg) {
		return m.approval == nil && !m.panelBusy()
	}
	return !m.takesKey() || !asksUser(h.msg)
}

func (m *model) releaseHeld() tea.Cmd {
	var cmds []tea.Cmd
	m.replaying = true
	defer func() { m.replaying = false }()
	for m.pictures == 0 {
		next := slices.IndexFunc(m.held, m.releasable)
		if next < 0 {
			break
		}
		h := m.held[next]
		m.held = slices.Delete(m.held, next, next+1)
		m.arrived, m.reheld = h.at, 0
		cmds = append(cmds, m.update(h.msg))
		m.bringBackAside()
	}
	return tea.Batch(cmds...)
}

func (m *model) readPictures(paths []string, stop func() tea.Cmd, then func(pictures) tea.Cmd) tea.Cmd {
	if len(paths) == 0 {
		return then(pictures{})
	}
	attach := m.cfg.Attach
	return m.offLoop(pictureJob{stop: stop, work: func() func() tea.Cmd {
		found, err := attach.Named(paths)
		return func() tea.Cmd { return then(pictures{found: found, err: err}) }
	}})
}

func (m *model) promptPaths(text string) []string {
	return m.inputNow().promptPaths(text)
}

func (s inputState) promptPaths(text string) []string {
	paths := agentdomain.PromptImagePaths(text)
	if s.value != s.recalled {
		return paths
	}
	return slices.DeleteFunc(paths, func(path string) bool { return !slices.Contains(s.recalledPaths, path) })
}

func (m *model) lookUpPictures(lookups []pictureLookup, then func([]stillNamed) tea.Cmd) tea.Cmd {
	images := make([][]conversation.Image, len(lookups))
	allGone := make([]stillNamed, len(lookups))
	reads := false
	for i, l := range lookups {
		images[i], allGone[i] = l.images()
		reads = reads || (len(images[i]) > 0 && len(agentdomain.PromptImagePaths(l.text)) > 0)
	}
	if !reads {
		return then(allGone)
	}
	attach := m.cfg.Attach
	return m.offLoop(pictureJob{stop: func() tea.Cmd { return then(allGone) }, work: func() func() tea.Cmd {
		found := make([]stillNamed, len(lookups))
		for i, l := range lookups {
			if len(images[i]) > 0 {
				found[i].paths, found[i].gone = attach.StillNamed(l.text, images[i])
			}
		}
		return func() tea.Cmd { return then(found) }
	}})
}
