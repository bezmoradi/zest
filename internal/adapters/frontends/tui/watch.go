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
	watch := m.session.Watch
	if watch == nil || m.run != nil || m.opening != nil || m.undoing != "" || m.quitting || !watch.Pending() {
		return nil
	}
	runner := m.session.Runner
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Wake(ctx)}
	})
}
