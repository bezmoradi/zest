package tui

import (
	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type otherLook struct {
	due   bool
	asked screen.LookQuestion
	given *screen.AnswerLook
	now   screen.AnswerLook
}

type lookMsg struct {
	asked screen.LookQuestion
	look  screen.AnswerLook
}

func (m *model) askLook() tea.Cmd {
	if m.opening != nil || m.quitting || m.live != nil || m.session.Info.ID == "" {
		return nil
	}
	if m.answers.given != nil {
		m.answers.now, m.answers.given = *m.answers.given, nil
		m.takeLook()
		m.restyle()
	}
	q := screen.LookQuestion{Session: m.session.Info.ID, Root: m.session.Info.Root, ReadOnly: m.readOnly, Light: m.onLight()}
	if !m.answers.due && q == m.answers.asked {
		return nil
	}
	m.answers.due, m.answers.asked = false, q
	return func() tea.Msg { return lookMsg{asked: q, look: m.cfg.Drawers.Look(q)} }
}

func (m *model) onLook(msg lookMsg) {
	changes := len(msg.look.Elements) > 0 || len(m.answers.now.Elements) > 0
	if changes && msg.asked == m.answers.asked && !m.answers.due {
		m.answers.given = &msg.look
	}
	m.sayDrawn()
}
