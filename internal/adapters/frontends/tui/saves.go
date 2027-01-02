package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	slowSave       = time.Second
	slowSaveNotice = "still saving; when another process holds the config file, Zest waits for it, up to 10 seconds"
)

type saveJob struct {
	ctx     context.Context
	stop    context.CancelFunc
	work    func(ctx context.Context) error
	done    func(err error)
	slow    string
	waited  bool
	quiet   bool
	started bool
}

type savedMsg struct {
	job *saveJob
	err error
}

type slowSaveMsg struct{ job *saveJob }

func (m *model) save(work func(ctx context.Context) error, done func(err error)) *saveJob {
	ctx, stop := context.WithCancel(m.parent)
	job := &saveJob{ctx: ctx, stop: stop, work: work, done: done, slow: slowSaveNotice}
	m.saves = append(m.saves, job)
	return job
}

func (job *saveJob) then(next func()) {
	done := job.done
	job.done = func(err error) {
		done(err)
		next()
	}
}

func (m *model) startSave() tea.Cmd {
	m.explainQuietSave()
	opens := m.opening != nil && m.opening.begun
	if len(m.saves) == 0 || m.saves[0].started || opens && !m.quitting {
		return nil
	}
	job := m.saves[0]
	job.started = true
	return tea.Batch(
		func() tea.Msg { return savedMsg{job: job, err: job.work(job.ctx)} },
		tea.Tick(slowSave, func(time.Time) tea.Msg { return slowSaveMsg{job: job} }),
	)
}

func (m *model) onSaved(msg savedMsg) {
	m.saves = slices.DeleteFunc(m.saves, func(job *saveJob) bool { return job == msg.job })
	msg.job.done(msg.err)
	msg.job.stop()
}

func (m *model) onSlowSave(msg slowSaveMsg) {
	switch {
	case !slices.Contains(m.saves, msg.job):
	case msg.job.quiet:
		msg.job.waited = true
	case m.panel == nil || m.panel.note != connectLeave:
		m.commitNote(msg.job.slow, asDetail)
	}
}

func (m *model) explainQuietSave() {
	if len(m.saves) == 0 || !m.saves[0].quiet || !m.saves[0].waited {
		return
	}
	userWaits := func(job *saveJob) bool { return !job.quiet }
	if !m.quitting && !slices.ContainsFunc(m.saves[1:], userWaits) {
		return
	}
	m.saves[0].quiet = false
	m.commitNote(m.saves[0].slow, asDetail)
}

func (m *model) stopSaves() {
	for _, job := range m.saves {
		job.stop()
	}
}

func (m *model) saveChoice(when string, shown []cell, save func(ctx context.Context) error) *saveJob {
	use := m.takeUse()
	return m.save(save, func(err error) {
		if err != nil {
			m.commitWarning(shownText(shown) + when + ", but it couldn't be saved: " + m.errorText(m.inNames(err)))
			return
		}
		m.countUse(use)
		m.commitChoice(when, append(slices.Clone(shown), cell{savedLine(when), asDetail})...)
		m.noteSaved("")
	})
}

func shownText(parts []cell) string {
	var text strings.Builder
	for _, s := range parts {
		text.WriteString(s.text)
	}
	return text.String()
}

func (m *model) saveInPanel(note string, work func(ctx context.Context) error, done func()) {
	p := m.panel
	var job *saveJob
	job = m.saveInPanelOr(note, work, done, func(err error) {
		stopped := job.ctx.Err() != nil
		switch {
		case p.typed && stopped:
			m.panelLeft(p)
			m.commitNote(panelTypedStop, asDetail)
		case p.typed:
			m.panelLeft(p)
			m.commitFailure(m.inNames(err), "")
		case !stopped:
			p.problem = m.errorText(m.inNames(err))
		}
	})
}

func (m *model) saveInPanelOr(note string, work func(ctx context.Context) error, done func(), failed func(err error)) *saveJob {
	p := m.panel
	before := p.note
	job := m.save(work, nil)
	p.stopSaving, p.problem, p.note = job.stop, "", note
	job.done = func(err error) {
		p.stopSaving, p.note = nil, before
		if err != nil {
			failed(err)
			return
		}
		done()
	}
	return job
}

func (m *model) panelBusy() bool {
	return m.panel != nil && m.panel.stopSaving != nil
}
