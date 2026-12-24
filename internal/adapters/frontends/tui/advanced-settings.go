package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	advancedTitle   = "Advanced"
	advancedRow     = "timeouts, limits and other less common settings"
	keyDefault      = "\x00default"
	keyFieldMax     = 2048
	panelKeyText    = "Enter to save, an empty value removes the key so its default applies · Esc to go back"
	keyDefaultLabel = "unset"
	keyDefaultAbout = "remove the key from the file, so its default applies"
	keyChecking     = "checking that it works · Esc to stop"
)

type keySavedMsg struct {
	panel   *settingsPanel
	key     string
	note    string
	literal string
	stopped bool
	err     error
}

type ConfigKey struct {
	Key     string
	Value   string
	Note    string
	Edit    string
	Choices []string
}

func (m *model) keyShown(k ConfigKey) string {
	switch {
	case k.Value == "":
		return "(" + m.sanitize(k.Note) + ")"
	case k.Note == "":
		return m.reveal(k.Value)
	}
	return m.reveal(k.Value) + " (" + m.sanitize(k.Note) + ")"
}

func (m *model) openAdvanced(key string) {
	p := m.panel
	keys, err := m.cfg.Settings.ConfigKeys()
	if err != nil {
		m.panelDone()
		m.commitFailure(err, "")
		return
	}
	p.keys = keys
	p.kind, p.title, p.text = settingAdvanced, advancedTitle, false
	p.choices = make([]settingChoice, 0, len(keys))
	for _, k := range keys {
		p.choices = append(p.choices, settingChoice{value: k.Key, cols: []string{k.Key, m.keyShown(k)}})
	}
	p.pick = max(pickOf(p.choices, key), 0)
	p.note = "a change is saved in the config file and applies at once; when a key has to wait, Zest says until when"
	p.editing = true
}

func (m *model) openKey(key string) {
	p := m.panel
	at := slices.IndexFunc(p.keys, func(k ConfigKey) bool { return k.Key == key })
	if at < 0 {
		return
	}
	k := p.keys[at]
	p.kind, p.key, p.title, p.problem, p.top = settingKey, key, key, "", 0
	p.note = "now " + m.keyShown(k)
	if len(k.Choices) == 0 {
		p.text, p.choices = true, nil
		p.field = lineField{limit: keyFieldMax}
		p.field.set(m.reveal(k.Edit))
		return
	}
	p.choices = make([]settingChoice, 0, len(k.Choices)+1)
	for _, c := range k.Choices {
		p.choices = append(p.choices, settingChoice{value: c, cols: []string{m.reveal(c)}})
	}
	p.choices = append(p.choices, settingChoice{value: keyDefault, cols: []string{keyDefaultLabel, keyDefaultAbout}})
	p.pick = max(pickOf(p.choices, k.Edit), 0)
	if k.Value == "" {
		p.pick = len(p.choices) - 1
	}
}

func (m *model) saveKey(value string) tea.Cmd {
	p := m.panel
	key := p.key
	if m.run != nil && slices.Contains(betweenRuns, key) {
		p.problem = keyDuringRun
		return nil
	}
	if key == readOnlyKey && value != "true" && m.readOnly {
		m.panel = nil
		return m.askLeave(func() tea.Cmd { return m.writeKey(p, value) })
	}
	return m.writeKey(p, value)
}

func (m *model) writeKey(p *settingsPanel, value string) tea.Cmd {
	key := p.key
	if value != keyDefault && value != "" {
		return m.setKey(p, value)
	}
	wrote, err := m.cfg.Settings.UnsetKey(key)
	if err != nil {
		m.keyFailed(p, err)
		return nil
	}
	if m.panel == p {
		m.panelDone()
	}
	if wrote {
		m.commitDone([]span{{key, m.th.plain}, {" removed from the config file, so its default applies", m.th.muted}})
	} else {
		m.commitInfo([]span{{key + " isn't set in the config file, so nothing was written", m.th.muted}})
	}
	if wrote || key == autopilotKey || key == readOnlyKey {
		m.useKey(key)
	}
	return nil
}

func (m *model) keyFailed(p *settingsPanel, err error) {
	if m.panel != p {
		m.commitFailure(err, "")
		return
	}
	p.problem = m.sanitize(err.Error())
}

func (m *model) setKey(p *settingsPanel, value string) tea.Cmd {
	key := p.key
	ctx, stop := context.WithCancel(m.parent)
	note, settings := p.note, m.cfg.Settings
	p.stopSaving, p.problem, p.note = stop, "", keyChecking
	return func() tea.Msg {
		literal, err := settings.SetKey(ctx, key, value)
		return keySavedMsg{panel: p, key: key, note: note, literal: literal, stopped: ctx.Err() != nil, err: err}
	}
}

func (m *model) onKeySaved(msg keySavedMsg) {
	p := msg.panel
	p.stopSaving()
	p.stopSaving, p.note = nil, msg.note
	if msg.err != nil {
		if !msg.stopped {
			m.keyFailed(p, msg.err)
		}
		return
	}
	if m.panel == p {
		m.panelDone()
	}
	m.commitDone([]span{{msg.key + " = " + m.reveal(msg.literal), m.th.plain}, {", saved in the config file", m.th.muted}})
	m.useKey(msg.key)
}

func (m *model) advancedKey(stroke string) (tea.Cmd, bool) {
	p := m.panel
	if p.kind != settingKey {
		return nil, false
	}
	switch stroke {
	case "esc", "ctrl+c":
		p.problem = ""
		m.openAdvanced(p.key)
		return nil, true
	case "left":
		if !p.text {
			m.openAdvanced(p.key)
			return nil, true
		}
	case "enter":
		if p.text {
			return m.saveKey(strings.TrimSpace(p.field.text())), true
		}
	}
	return nil, false
}
