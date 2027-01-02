package tui

import (
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type OtherItems interface {
	Names() []string
	Off() []string
	Ask(q screen.Question)
	Texts() map[string]screen.ShortText
	Notices() []string
	Runs() []screen.OtherRuns
}

type otherItems struct {
	names []string
	due   bool
	last  screen.Question
}

type itemsChangedMsg struct{}

func (u *UI) ItemsChanged() error {
	return u.send(itemsChangedMsg{})
}

func (m *model) takeOtherItems() {
	m.answers.due = true
	m.closeOtherScreen()
	m.leaveWords()
	m.commands, m.words.signs = m.cfg.Drawers.Commands(), m.cfg.Drawers.Signs()
	m.others = otherItems{names: m.cfg.Others.Names(), due: true}
	m.asked = askedItems{}
	m.layout = m.arranged()
	m.sayMissing()
}

func (m *model) askOtherItems() {
	if len(m.others.names) == 0 || m.opening != nil || m.quitting {
		return
	}
	q := screen.Question{Session: m.session.Info.ID, Root: m.session.Info.Root, ReadOnly: m.readOnly, Status: screen.StatusForOthers(m.status())}
	if !m.others.due && q == m.others.last {
		return
	}
	m.others.due, m.others.last = false, q
	m.cfg.Others.Ask(q)
}

func (m *model) onItemsChanged() {
	m.asked = askedItems{}
	for _, text := range m.cfg.Others.Notices() {
		m.commitNotice(agentdomain.Notice{Text: text, Own: []string{"`/reload`", "`/extensions`"}})
	}
}
