package tui

import (
	tea "charm.land/bubbletea/v2"
)

type UpdateOutcome struct {
	Text      string
	Installed bool
}

type updateDoneMsg struct {
	done    UpdateOutcome
	notices []string
	err     error
}

func (m *model) updateCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitUsage("usage: /update, with no arguments")
		return nil
	}
	if m.cfg.Update == nil {
		m.commitUsage("/update isn't available in this session")
		return nil
	}
	if m.updating {
		m.commitInfo([]span{{"an update is already running", m.th.muted}})
		return nil
	}
	m.updating = true
	m.commitInfo([]span{{"looking for a newer Zest release", m.th.muted}})
	update := m.cfg.Update
	return func() tea.Msg {
		var notices []string
		done, err := update(func(notice string) error {
			notices = append(notices, notice)
			return nil
		})
		return updateDoneMsg{done: done, notices: notices, err: err}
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
	line := []span{{m.sanitize(msg.done.Text), m.th.plain}}
	if msg.done.Installed {
		m.commitDone(line)
		return
	}
	m.commitInfo(line)
}
