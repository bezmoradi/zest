package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (m *model) retryCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitUsage("usage: /retry, with no arguments")
		return nil
	}
	runner := m.session.Runner
	if err := runner.CanRetry(); err != nil {
		m.commitNothingToDo(err)
		return nil
	}
	m.commitInfo([]span{{"sending the last request again", m.th.muted}})
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Retry(ctx)}
	})
}

func (m *model) commitNothingToDo(err error) {
	m.refused = true
	m.commitWrapped(span{"  ", m.th.plain}, m.sanitize(err.Error()), m.th.muted)
}

func (m *model) compactCommand(text string) tea.Cmd {
	focus, err := agentdomain.CompactFocus(text)
	if err != nil {
		m.commitUsage(m.sanitize(err.Error()))
		return nil
	}
	runner := m.session.Runner
	if err := runner.CanCompact(); err != nil {
		m.commitNothingToDo(err)
		return nil
	}
	return m.startWork("compacting the conversation", func(ctx context.Context) tea.Msg {
		return compactDoneMsg{end: runner.Compact(ctx, focus)}
	})
}

func (m *model) onCompactDone(end agentdomain.RunEnd) tea.Cmd {
	cmd := m.onRunDone()
	m.releaseIfLifted()
	if end.Reason == agentdomain.EndFinished {
		m.commitDone([]span{{"conversation compacted; the full history stays saved", m.th.plain}})
		return cmd
	}
	m.commitEnd(end)
	m.resume = ""
	return cmd
}

func (m *model) retryHint(end agentdomain.RunEnd) {
	if m.quitting || !end.CanResend() || m.session.Runner == nil || m.session.Runner.CanRetry() != nil {
		return
	}
	m.commitInfo([]span{{"/retry", m.th.accent}, {" sends the same request again", m.th.muted}})
}
