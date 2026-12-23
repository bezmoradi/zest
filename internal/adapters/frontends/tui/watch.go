package tui

import (
	"cmp"
	"context"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
)

type watchReadyMsg struct {
	watch agentports.ShellWatch
}

func (m *model) listenWatch() tea.Cmd {
	if m.watchStop != nil {
		close(m.watchStop)
		m.watchStop = nil
	}
	m.releaseNews()
	m.wakeAfterList = false
	watch := m.session.Watch
	if watch == nil {
		return nil
	}
	stop := make(chan struct{})
	m.watchStop = stop
	return waitWatch(watch, stop)
}

func waitWatch(watch agentports.ShellWatch, stop <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-watch.Ready():
			return watchReadyMsg{watch: watch}
		case <-stop:
			return nil
		}
	}
}

func (m *model) onWatchReady(msg watchReadyMsg) tea.Cmd {
	if msg.watch != m.session.Watch || m.watchStop == nil {
		return nil
	}
	return tea.Batch(waitWatch(msg.watch, m.watchStop), m.wakeIfDue())
}

func (m *model) wakeIfDue() tea.Cmd {
	if !m.wakeDue() {
		return nil
	}
	if m.choosingSession() {
		m.wakeAfterList = true
		return nil
	}
	if refusal := m.session.Runner.WakeRefusal(); refusal != "" {
		m.holdNews(refusal)
		return nil
	}
	return m.wake()
}

func (m *model) wakeDue() bool {
	return m.heldFor == "" && m.canWake()
}

func (m *model) canWake() bool {
	watch := m.session.Watch
	return watch != nil && m.run == nil && m.opening == nil && m.undoing == "" && !m.quitting && watch.Pending()
}

func (m *model) choosingSession() bool {
	p := m.panel
	return p != nil && p.direct && (p.kind == settingSession || p.kind == settingFork)
}

func (m *model) wakeAfterTheList() tea.Cmd {
	if !m.wakeAfterList || m.choosingSession() {
		return nil
	}
	m.wakeAfterList = false
	return m.wakeIfDue()
}

func (m *model) wake() tea.Cmd {
	runner := m.session.Runner
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Wake(ctx)}
	})
}

func (m *model) goOn(finished, wake bool) tea.Cmd {
	next := m.afterRun(finished)
	if wake {
		return tea.Batch(next, m.wakeIfDue())
	}
	m.holdIfDue()
	return next
}

func (m *model) holdIfDue() {
	if m.wakeDue() {
		m.holdNews(cmp.Or(m.session.Runner.WakeRefusal(), agentdomain.WakeAfterStop))
		m.heldAfterStop = true
	}
}

func (m *model) holdNews(why string) {
	m.heldFor = why
	m.commitNotice(why)
}

func (m *model) releaseNews() {
	m.heldFor, m.heldAfterStop = "", false
}

func (m *model) releaseIfLifted() bool {
	if m.heldFor == "" || m.heldFor == agentdomain.WakeAfterStop || m.session.Runner.WakeRefusal() == m.heldFor {
		return false
	}
	m.releaseNews()
	return true
}

func (m *model) goOnIfLifted() tea.Cmd {
	afterStop := m.heldAfterStop
	if !m.canWake() || !m.releaseIfLifted() {
		return nil
	}
	if afterStop {
		m.holdIfDue()
		return nil
	}
	return m.wakeIfDue()
}
