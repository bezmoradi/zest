package tui

import (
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
	m.heldSaid = ""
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
	if !m.wakeDue() || m.wakeRefused() {
		return nil
	}
	return m.wake()
}

func (m *model) wake() tea.Cmd {
	runner := m.session.Runner
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Wake(ctx)}
	})
}

func (m *model) goOn(finished, wake bool) tea.Cmd {
	next := m.afterRun(finished)
	switch {
	case !m.wakeDue() || m.wakeRefused():
		return next
	case wake:
		return tea.Batch(next, m.wake())
	}
	m.sayHeld(agentdomain.WakeAfterStop)
	return next
}

func (m *model) wakeDue() bool {
	watch := m.session.Watch
	return watch != nil && m.run == nil && m.opening == nil && m.undoing == "" && !m.quitting && watch.Pending()
}

func (m *model) wakeRefused() bool {
	refusal := m.session.Runner.WakeRefusal()
	if refusal == "" {
		return false
	}
	m.sayHeld(refusal)
	return true
}

func (m *model) sayHeld(why string) {
	if m.heldSaid == why {
		return
	}
	m.heldSaid = why
	m.commitNotice(why)
}
