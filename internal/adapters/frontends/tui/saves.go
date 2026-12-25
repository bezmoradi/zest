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
	panelSaving    = "saving · Esc to stop"
)

type saveJob struct {
	ctx     context.Context
	stop    context.CancelFunc
	work    func(ctx context.Context) error
	done    func(err error)
	slow    string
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
	if len(m.saves) == 0 || m.saves[0].started {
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
	if slices.Contains(m.saves, msg.job) && (m.panel == nil || m.panel.note != connectLeave) {
		m.commitInfo([]span{{msg.job.slow, m.th.muted}})
	}
}

func (m *model) stopSaves() {
	for _, job := range m.saves {
		job.stop()
	}
}

func (m *model) saveChoice(when string, shown []span, save func(ctx context.Context) error) *saveJob {
	use := m.takeUse()
	return m.save(save, func(err error) {
		if err != nil {
			m.commitWarning(shownText(shown) + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
			return
		}
		m.countUse(use)
		m.commitChoice(when, append(slices.Clone(shown), span{savedLine(when), m.th.muted})...)
		m.noteFileProblem()
	})
}

func shownText(parts []span) string {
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
			m.commitInfo([]span{{panelTypedStop, m.th.muted}})
		case p.typed:
			m.panelLeft(p)
			m.commitFailure(err, "")
		case !stopped:
			p.problem = m.sanitize(err.Error())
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
