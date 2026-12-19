package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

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
	case m.approval != nil:
		names := make([]string, 0, len(msg.found))
		for _, l := range msg.found {
			names = append(names, fmt.Sprintf("%s (process group %d)", m.sanitize(l.Command), l.Launch.PGID))
		}
		m.commitWarning(fmt.Sprintf("%s from a session that crashed still %s, and Zest leaves %s running: %s; stop each with kill -TERM -<process group>",
			plural(len(msg.found), "background command", "background commands"), runs(len(msg.found)), them(len(msg.found)), strings.Join(names, "; ")))
		return nil
	}
	m.localPrompt++
	m.approval = &pendingApproval{kind: promptLeftovers, id: localPromptBase + m.localPrompt, shown: time.Now(), leftovers: msg.found}
	m.markApprovalSeen()
	m.input.Blur()
	m.notify(notifyApproval)
	return nil
}

func (m *model) answerLeftovers(stop bool) tea.Cmd {
	leftovers := m.approval.leftovers
	m.closeApproval()
	if !stop {
		m.commitInfo([]span{{"left " + plural(len(leftovers), "command", "commands") + " a crashed session started running", m.th.muted}})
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
	m.commitDone([]span{{"stopped " + plural(msg.count, "command", "commands") + " a crashed session left running", m.th.plain}})
}

func runs(n int) string {
	if n == 1 {
		return "runs"
	}
	return "run"
}

func them(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}
