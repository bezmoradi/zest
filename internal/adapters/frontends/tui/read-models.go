package tui

import (
	"context"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
)

const onlyKnownModels = "only the models Zest knows are here"

type ReadModels func(ctx context.Context) ([]ModelChoice, error)

type modelsReadMsg struct {
	provider string
	plan     string
	unlisted string
	models   []ModelChoice
	err      error
}

func (m *model) unlistedModel() string {
	for _, id := range []string{m.session.Info.Model, m.session.ExploreModel, m.session.BuilderModel} {
		if id != "" && !m.holdsModel(id) {
			return id
		}
	}
	return ""
}

func (m *model) holdsModel(id string) bool {
	return slices.ContainsFunc(m.cfg.Models, func(c ModelChoice) bool { return c.ID == id })
}

func (m *model) readModels() tea.Cmd {
	if !m.wantsModels || m.readingModels {
		return nil
	}
	m.wantsModels = false
	m.readingModels = true
	read, ctx := m.cfg.ReadModels, m.parent
	answer := modelsReadMsg{provider: m.cfg.Provider, plan: m.cfg.Plan.Name}
	if !m.modelsOpen() {
		answer.unlisted = m.unlistedModel()
	}
	return func() tea.Msg {
		answer.models, answer.err = read(ctx)
		return answer
	}
}

func (m *model) modelsOpen() bool {
	return m.panel != nil && m.panel.editing && m.panel.find != nil && m.panel.choosesModel()
}

func (m *model) onModelsRead(msg modelsReadMsg) {
	m.readingModels = false
	if msg.provider != m.cfg.Provider || msg.plan != m.cfg.Plan.Name {
		return
	}
	switch {
	case msg.err == nil:
		m.cfg.Models = msg.models
		if m.modelsOpen() {
			m.panel.behindQuestion(func() { m.panel.moreModels(m.modelsWith(m.modelOfList())) })
		}
	case m.modelsOpen():
		m.panel.behindQuestion(func() { m.panel.addNote(m.unreadModels(msg.err, onlyKnownModels)) })
	case msg.unlisted != "" && m.cfg.Estimates:
		m.commitWarning(m.unreadModels(msg.err, fmt.Sprintf("Zest estimates the context window and cost of %s", m.reveal(msg.unlisted))))
	}
}

func (m *model) unreadModels(err error, so string) string {
	return fmt.Sprintf("%s's model list can't be read, so %s: %s", m.providerInUse(), so, m.errorText(err))
}

func (p *settingsPanel) moreModels(read []settingChoice) {
	p.find.every = withMore(p.find.every, read)
	if p.find.typed() {
		p.narrow()
		return
	}
	p.choices = p.find.every
}

func withMore(shown, read []settingChoice) []settingChoice {
	for _, c := range read {
		if at := pickOf(shown, c.value); at >= 0 {
			shown[at] = c
		} else {
			shown = append(shown, c)
		}
	}
	return shown
}
