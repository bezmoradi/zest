package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (m *model) retryCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitError("usage: `/retry`, with no arguments")
		return nil
	}
	runner := m.session.Runner
	if err := runner.CanRetry(); err != nil {
		m.commitNothingToDo(err)
		return nil
	}
	m.commitNote("sending the last request again", asDetail)
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Retry(ctx)}
	})
}

func (m *model) commitNothingToDo(err error) {
	m.using = ""
	m.commitNote(m.errorText(err), asDetail)
}

func (m *model) compactCommand(text string) tea.Cmd {
	focus, err := agentdomain.CompactFocus(text)
	if err != nil {
		m.commitError(m.errorText(err))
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
	cmd := m.onRunDone(end)
	m.releaseIfLifted()
	if end.Reason == agentdomain.EndFinished {
		m.commitDone([]cell{{"conversation compacted; the full history stays saved", asValue}})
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
	m.commitInfo([]cell{{"`/retry` sends the same request again", asDetail}})
}
