package tui

import (
	tea "charm.land/bubbletea/v2"
)

type updateDoneMsg struct {
	text    string
	notices []string
	err     error
}

func (m *model) updateCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitInfo([]span{{"usage: /update, with no arguments", m.th.danger}})
		return nil
	}
	if m.cfg.Update == nil {
		m.commitInfo([]span{{"/update isn't available in this session", m.th.danger}})
		return nil
	}
	if m.updating {
		m.commitInfo([]span{{"an update is already running", m.th.danger}})
		return nil
	}
	m.updating = true
	m.commitInfo([]span{{"looking for a newer Zest release", m.th.muted}})
	update := m.cfg.Update
	return func() tea.Msg {
		var notices []string
		text, err := update(func(notice string) error {
			notices = append(notices, notice)
			return nil
		})
		return updateDoneMsg{text: text, notices: notices, err: err}
	}
}

func (m *model) onUpdateDone(msg updateDoneMsg) {
	m.updating = false
	for _, notice := range msg.notices {
		m.commitWarning(m.sanitize(notice))
	}
	if msg.err != nil {
		m.commitFailure(msg.err, "Zest wasn't changed")
		return
	}
	m.commitInfo([]span{{m.sanitize(msg.text), m.th.plain}})
}
