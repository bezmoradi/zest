package tui

import (
	"context"
	"errors"
	"fmt"
)

func (m *model) applyBuilder(value string, save bool) error {
	if m.cfg.Settings == nil {
		return errors.New("builder mode can't be changed in this session")
	}
	on := value == "on"
	when := fromNextPrompt
	if on == m.builderOn {
		when = alreadyInUse
	}
	if err := m.useBuilder(on); err != nil {
		return err
	}
	shown := "builder " + value
	if !save {
		m.commitChoice(when, cell{shown, asValue}, cell{sessionLine(when), asDetail})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []cell{{shown, asValue}}, func(ctx context.Context) error { return settings.SaveBuilder(ctx, on) })
	return nil
}

func (m *model) useBuilder(on bool) error {
	if m.session.Builder == nil {
		return errors.New("builder mode can't be changed in this session")
	}
	if err := m.session.Builder.SetBuilder(m.parent, on); err != nil {
		return fmt.Errorf("couldn't switch builder mode: %w", err)
	}
	m.builderOn, m.builderChosen = on, true
	return nil
}

func (m *model) carryBuilder() {
	if m.session.Builder == nil {
		m.builderOn = false
		return
	}
	if !m.builderChosen {
		m.builderOn = m.session.Builder.BuilderOn()
		return
	}
	if err := m.session.Builder.SetBuilder(m.parent, m.builderOn); err != nil {
		m.commitWarning("couldn't keep builder " + onOff(m.builderOn) + " for this session: " + m.errorText(err))
		m.builderOn = m.session.Builder.BuilderOn()
	}
}
