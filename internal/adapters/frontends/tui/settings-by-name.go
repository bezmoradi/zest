package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

const settingPathMark = ">"

func (m *model) settingItem(s setting) slashCommand {
	name := "/" + s.typed()
	item := slashCommand{key: name + " [<value>]", about: s.about, fill: name, setting: &s}
	if m.skillCommand(name) {
		item.key, item.fill = item.shown(), item.shown()
	}
	return item
}

func (m *model) settingWords(s setting) []settingChoice {
	if m.cfg.Settings == nil {
		return nil
	}
	values := m.cfg.Settings.KeyChoices(s.keyFor(m.cfg.Provider))
	words := make([]settingChoice, 0, len(values))
	for _, value := range values {
		words = append(words, settingChoice{value: switchWord(value)})
	}
	return words
}

func (m *model) settingCommand(s setting, args []string, value string) tea.Cmd {
	if m.cfg.Settings == nil && !slices.Contains([]settingKind{settingAutopilot, settingReadOnly}, s.kind) {
		m.commitUsage("/" + s.typed() + " isn't available in this session")
		return nil
	}
	if len(args) == 0 {
		m.openDirect(s)
		if s.kind == settingTheme {
			return m.askColors()
		}
		return nil
	}
	if s.key == telemetryHeadersKey {
		m.commitUsage("usage: /" + s.typed() + ", with no arguments: " + headersByHand)
		return nil
	}
	if value == keyDefaultLabel && s.unsets() && m.cfg.Settings != nil {
		return m.saveTyped(s, keyDefault)
	}
	if !m.hasScreen(s.kind) {
		return m.keyCommand(s, value)
	}
	switch s.kind {
	case settingModel:
		return m.modelCommand(args)
	case settingEffort:
		m.effortCommand(args)
	case settingTheme:
		m.themeCommand(args)
		return m.askColors()
	case settingAutopilot:
		m.autopilotCommand(args)
	case settingReadOnly:
		return m.readOnlyCommand(args)
	case settingVerbosity:
		m.verbosityCommand(args)
	case settingProvider:
		m.providerCommand(s, value)
	case settingLimit:
		m.limitCommand(value)
	default:
		m.switchCommand(s, value)
	}
	return nil
}

func (m *model) keyCommand(s setting, value string) tea.Cmd {
	if words := m.settingWords(s); len(words) > 0 {
		if !m.listed(words, value, s.inSentence()) {
			return nil
		}
		value = m.cfg.Settings.KeyChoices(s.keyFor(m.cfg.Provider))[pickOf(words, value)]
	}
	return m.saveTyped(s, value)
}

func (m *model) saveTyped(s setting, value string) tea.Cmd {
	p := &settingsPanel{direct: true, editing: true, typed: true, use: m.takeUse()}
	p.show(settingKey, s, s.keyFor(m.cfg.Provider))
	p.text = true
	p.field = lineField{limit: keyFieldMax}
	if value != keyDefault {
		p.field.set(value)
	}
	m.panel = p
	return m.saveKey(value)
}

func (m *model) providerCommand(s setting, name string) {
	m.openDirect(s)
	p := m.panel
	if p == nil {
		return
	}
	if !m.listed(p.choices, name, "provider") {
		m.panel = nil
		return
	}
	p.pick, p.typed, p.use = pickOf(p.choices, name), true, m.takeUse()
	m.saveProvider(name)
}

func (m *model) limitCommand(dollars string) {
	if err := m.chooseLimit(dollars); err != nil {
		m.commitFailure(err, "")
	}
}

func (m *model) switchCommand(s setting, value string) {
	if !m.listed(m.settingWords(s), value, s.inSentence()) {
		return
	}
	var err error
	if s.kind == settingWeb {
		err = m.applyWeb(value == settingOn)
	} else {
		err = m.chooseSetting(s.kind, value)
	}
	if err != nil {
		m.commitFailure(err, "")
	}
}
