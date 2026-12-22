package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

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
	m.refusalSaid = false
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
	runner := m.session.Runner
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Wake(ctx)}
	})
}

func (m *model) wakeDue() bool {
	watch := m.session.Watch
	return watch != nil && m.run == nil && m.opening == nil && m.undoing == "" && !m.quitting && watch.Pending()
}

func (m *model) wakeRefused() bool {
	refusal := m.session.Runner.WakeRefusal()
	if refusal != "" && !m.refusalSaid {
		m.refusalSaid = true
		m.commitNotice(refusal)
	}
	return refusal != ""
}
