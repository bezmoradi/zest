package tui

import "errors"

func (m *model) builderRow() string {
	return onOff(m.builderOn)
}

func (m *model) applyBuilder(value string, save bool) error {
	if m.session.Builder == nil || m.cfg.Settings == nil {
		return errors.New("builder mode can't be changed in this session")
	}
	on := value == "on"
	when := " from the next prompt"
	if on == m.builderOn {
		when = alreadyInUse
	}
	if err := m.session.Builder.SetBuilder(m.parent, on); err != nil {
		return err
	}
	m.builderOn, m.builderChosen = on, true
	shown := "builder " + value
	if !save {
		m.commitChoice(when, span{shown, m.th.plain}, span{sessionLine(when), m.th.muted})
		return nil
	}
	if err := m.cfg.Settings.SaveBuilder(on); err != nil {
		m.commitWarning(shown + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
		return nil
	}
	m.commitChoice(when, span{shown, m.th.plain}, span{savedLine(when), m.th.muted})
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
		m.commitWarning("couldn't keep builder " + onOff(m.builderOn) + " for this session: " + m.sanitize(err.Error()))
		m.builderOn = m.session.Builder.BuilderOn()
	}
}
