package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

type FindModel func(ctx context.Context, id string) (bool, error)

type modelFoundMsg struct {
	provider string
	id       string
	found    bool
	err      error
	use      string
}

func (m *model) findModel(id string) tea.Cmd {
	m.commitInfo([]span{{fmt.Sprintf("looking for %s in %s's model list", m.reveal(id), m.providerLabel(m.cfg.Provider)), m.th.muted}})
	find, ctx, provider, use := m.cfg.FindModel, m.parent, m.cfg.Provider, m.takeUse()
	return func() tea.Msg {
		found, err := find(ctx, id)
		return modelFoundMsg{provider: provider, id: id, found: found, err: err, use: use}
	}
}

func (m *model) onModelFound(msg modelFoundMsg) {
	stays := "the model stays " + m.reveal(m.session.Info.Model)
	switch {
	case msg.err != nil:
		m.commitFailure(fmt.Errorf("couldn't use %s: %w", msg.id, msg.err), stays)
	case !msg.found:
		m.commitFailure(fmt.Errorf("%s has no model %s", m.providerLabel(msg.provider), msg.id), stays)
	case msg.provider != m.cfg.Provider || m.run != nil || m.panel != nil:
		m.commitWarning(fmt.Sprintf("%s is there, but you went on before it was found, so %s; type /model %s again to use it", m.reveal(msg.id), stays, m.reveal(msg.id)))
	default:
		m.counted(msg.use, func() { m.chooseModel(msg.id) })
	}
}

func (m *model) chooseModel(id string) {
	if err := m.chooseSetting(settingModel, id); err != nil {
		m.commitFailure(err, "the model stays "+m.reveal(m.session.Info.Model))
	}
}
