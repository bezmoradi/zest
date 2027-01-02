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
	pick     foundModel
}

type foundModel struct {
	command string
	stays   string
	choose  func(id string) tea.Cmd
}

func (m *model) sessionModel() foundModel {
	return foundModel{
		command: "/model",
		stays:   "the model stays " + m.reveal(m.session.Info.Model),
		choose:  m.chooseModel,
	}
}

func (m *model) savedModel(s setting) foundModel {
	return foundModel{
		command: "/" + s.typed(),
		stays:   "nothing was saved",
		choose:  func(id string) tea.Cmd { return m.saveTyped(s, id) },
	}
}

func (m *model) findModel(id string, pick foundModel) tea.Cmd {
	m.commitNote(fmt.Sprintf("looking for %s in %s's model list", m.reveal(id), m.providerLabel(m.cfg.Provider)), asDetail)
	find, ctx, provider, use := m.cfg.FindModel, m.parent, m.cfg.Provider, m.takeUse()
	return func() tea.Msg {
		found, err := find(ctx, id)
		return modelFoundMsg{provider: provider, id: id, found: found, err: err, use: use, pick: pick}
	}
}

func (m *model) onModelFound(msg modelFoundMsg) (cmd tea.Cmd) {
	switch {
	case msg.err != nil:
		m.commitFailure(fmt.Errorf("couldn't use %s: %w", msg.id, msg.err), msg.pick.stays)
	case !msg.found:
		m.commitFailure(fmt.Errorf("%s has no model %s", m.providerLabel(msg.provider), msg.id), msg.pick.stays)
	case msg.provider != m.cfg.Provider || m.works() || m.panel != nil:
		m.commitWarning(fmt.Sprintf("%s is there, but you went on before it was found, so %s; type `%s %s` again to use it", m.reveal(msg.id), msg.pick.stays, msg.pick.command, m.reveal(msg.id)))
	default:
		m.counted(msg.use, func() { cmd = msg.pick.choose(msg.id) })
	}
	return cmd
}

func (m *model) chooseModel(id string) tea.Cmd {
	return m.testedFirst(id, func() tea.Cmd {
		m.useChosen(id)
		return nil
	})
}

func (m *model) useChosen(id string) {
	if err := m.chooseSetting(settingModel, id); err != nil {
		m.commitFailure(err, "the model stays "+m.reveal(m.session.Info.Model))
	}
}
