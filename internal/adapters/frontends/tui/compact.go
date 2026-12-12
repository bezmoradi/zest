package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (m *model) retryCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitInfo([]span{{"usage: /retry, with no arguments", m.th.danger}})
		return nil
	}
	runner := m.session.Runner
	if err := runner.CanRetry(); err != nil {
		m.commitInfo([]span{{m.sanitize(err.Error()), m.th.muted}})
		return nil
	}
	m.commitNotice("sending the last request again")
	return m.startWork("working", func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: runner.Retry(ctx)}
	})
}

func (m *model) compactCommand(text string) tea.Cmd {
	focus, err := agentdomain.CompactFocus(text)
	if err != nil {
		m.commitInfo([]span{{m.sanitize(err.Error()), m.th.danger}})
		return nil
	}
	runner := m.session.Runner
	if err := runner.CanCompact(); err != nil {
		m.commitInfo([]span{{m.sanitize(err.Error()), m.th.muted}})
		return nil
	}
	return m.startWork("compacting the conversation", func(ctx context.Context) tea.Msg {
		return compactDoneMsg{end: runner.Compact(ctx, focus)}
	})
}

func (m *model) onCompactDone(end agentdomain.RunEnd) tea.Cmd {
	cmd := m.onRunDone()
	if end.Reason == agentdomain.EndFinished {
		m.commitNotice("conversation compacted: the next request starts from its summary, and the journal keeps the full record")
		return cmd
	}
	m.commitEnd(end)
	return cmd
}

func (m *model) retryHint(end agentdomain.RunEnd) {
	if m.quitting || !agentdomain.Retryable(end.Reason.String()) || m.session.Runner == nil || m.session.Runner.CanRetry() != nil {
		return
	}
	m.commitInfo([]span{{"/retry", m.th.accent}, {" sends the same request again", m.th.muted}})
}
