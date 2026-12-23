package tui

import (
	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type leftoversMsg struct {
	found []session.Leftover
	err   error
}

type leftoversStoppedMsg struct {
	count int
	err   error
}

func (m *model) scanLeftovers() tea.Cmd {
	find := m.cfg.Leftovers
	if find == nil {
		return nil
	}
	ctx := m.parent
	return func() tea.Msg {
		found, err := find(ctx)
		return leftoversMsg{found: found, err: err}
	}
}

func (m *model) onLeftovers(msg leftoversMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		m.commitWarning("couldn't look for commands a crashed session left running: " + m.sanitize(msg.err.Error()))
		return nil
	case len(msg.found) == 0 || m.quitting:
		return nil
	}
	m.localPrompt++
	question := &pendingApproval{kind: promptLeftovers, id: localPromptBase + m.localPrompt, leftovers: msg.found}
	if m.approval != nil {
		m.setAside = append(m.setAside, question)
		return nil
	}
	flushed := m.openPrompt(question)
	m.notify(notifyApproval)
	return flushed
}

func (m *model) answerLeftovers(stop bool) tea.Cmd {
	leftovers := m.approval.leftovers
	m.closeApproval()
	if !stop {
		m.commitInfo([]span{{"left " + agentdomain.CountOf(len(leftovers), "command", "commands") + " a crashed session started running", m.th.muted}})
		return nil
	}
	halt := m.cfg.StopLeftovers
	ctx := m.parent
	return func() tea.Msg {
		return leftoversStoppedMsg{count: len(leftovers), err: halt(ctx, leftovers)}
	}
}

func (m *model) onLeftoversStopped(msg leftoversStoppedMsg) {
	if msg.err != nil {
		m.commitWarning("couldn't stop every command a crashed session left running: " + m.sanitize(msg.err.Error()))
		return
	}
	m.commitDone([]span{{"stopped " + agentdomain.CountOf(msg.count, "command", "commands") + " a crashed session left running", m.th.plain}})
}
