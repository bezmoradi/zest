package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	keyDefault      = "\x00default"
	keyFieldMax     = 2048
	panelKeyText    = "Enter to save, an empty value removes the key so its default applies · Esc to go back"
	panelTypedStop  = "stopped; nothing was written"
	keyDefaultLabel = "unset"
	keyDefaultAbout = "remove the key from the file, so its default applies"
	keyDefaultModel = "the default model"
	keyChecking     = "checking that it works · Esc to stop"
	headersByHand   = "their values are secrets, so edit them in the config file by hand"
	cantBeRead      = "can't be read"
	settingOn       = "on"
	settingOff      = "off"
)

type settingUnit int

const (
	unitText settingUnit = iota
	unitNumber
	unitSeconds
	unitBytes
	unitTokens
	unitDays
	unitDollars
)

var unitWords = map[settingUnit]string{
	unitText:    "value",
	unitNumber:  "number",
	unitSeconds: "seconds",
	unitBytes:   "bytes",
	unitTokens:  "tokens",
	unitDays:    "days",
	unitDollars: "dollars",
}

func (u settingUnit) asks() string {
	switch u {
	case unitText, unitNumber:
		return ""
	}
	return "In " + unitWords[u] + separator
}

func (u settingUnit) shown(value string) string {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return value
	}
	switch u {
	case unitNumber:
		return conversation.GroupDigits(n)
	case unitSeconds:
		return durationWords(time.Duration(n) * time.Second)
	case unitBytes:
		return bytesWords(n)
	case unitTokens:
		return conversation.GroupDigits(n) + " tokens"
	case unitDays:
		return agentdomain.CountOf(int(n), "day", "days")
	}
	return value
}

func durationWords(d time.Duration) string {
	var parts []string
	for _, unit := range []struct {
		size      time.Duration
		one, many string
	}{{time.Hour, "hour", "hours"}, {time.Minute, "minute", "minutes"}, {time.Second, "second", "seconds"}} {
		if n := int(d / unit.size); n > 0 {
			parts = append(parts, agentdomain.CountOf(n, unit.one, unit.many))
			d %= unit.size
		}
	}
	return strings.Join(parts, " ")
}

func bytesWords(n int64) string {
	const kib, mib = 1 << 10, 1 << 20
	switch {
	case n > 0 && n%mib == 0:
		return conversation.GroupDigits(n/mib) + " MiB"
	case n > 0 && n%kib == 0:
		return conversation.GroupDigits(n/kib) + " KiB"
	}
	return conversation.GroupDigits(n) + " bytes"
}

type ConfigKey struct {
	Key   string
	Value string
	Note  string
}

func (m *model) valueShown(s setting, k ConfigKey) string {
	switch {
	case k.Value == "" && s.empty != "":
		return s.empty
	case k.Value == "":
		return m.sanitize(k.Note)
	case k.Value == "0" && s.zero != "":
		return s.zero
	case s.key == exploreModelKey:
		return m.modelName(k.Value)
	case s.key == commandsKey:
		return m.reveal(shortcutShown(k.Value))
	case s.unit == unitText:
		return m.reveal(switchWord(k.Value))
	}
	return m.reveal(s.unit.shown(k.Value))
}

func switchWord(value string) string {
	switch value {
	case "true":
		return settingOn
	case "false":
		return settingOff
	}
	return value
}

func (m *model) keyChoices(s setting) []settingChoice {
	values := m.cfg.Settings.KeyChoices(s.keyFor(m.cfg.Provider))
	choices := make([]settingChoice, 0, len(values)+1)
	for _, value := range values {
		choices = append(choices, settingChoice{value: value, cols: []string{m.reveal(switchWord(value))}})
	}
	if slices.Equal(values, []string{"true", "false"}) {
		slices.Reverse(choices)
	}
	return choices
}

func unsetChoice(kind settingKind) settingChoice {
	about := keyDefaultAbout
	if kind == settingModel {
		about = keyDefaultModel
	}
	return settingChoice{value: keyDefault, cols: []string{keyDefaultLabel, about}}
}

func (m *model) openKey(s setting) {
	p := m.panel
	if p.values == nil {
		if err := m.readSettings(p); err != nil {
			m.commitFailure(err, "")
			return
		}
	}
	key := s.keyFor(m.cfg.Provider)
	k, read := p.values[key]
	if !read {
		if p.direct {
			m.commitError(p.unread)
		}
		return
	}
	p.show(settingKey, s, key)
	p.editing = true
	if s.key == telemetryHeadersKey {
		p.note = "now " + m.valueShown(s, k) + "; " + headersByHand
		return
	}
	if s.key == commandsKey {
		m.askShortcut()
		return
	}
	if p.choices = m.keyChoices(s); len(p.choices) == 0 {
		if shown := m.valueShown(s, k); shown != k.Value {
			p.note = "now " + shown
		}
		if k.Value != "" && k.Note != "" {
			p.note = strings.TrimSpace(p.note + " (" + m.sanitize(k.Note) + ")")
		}
		p.text, p.asks = true, s.unit.asks()
		p.field = lineField{limit: keyFieldMax}
		p.field.set(m.reveal(k.Value))
		return
	}
	p.choices = append(p.choices, unsetChoice(settingKey))
	if p.pick = pickOf(p.choices, k.Value); p.pick < 0 {
		p.pick = len(p.choices) - 1
	}
}

func (p *settingsPanel) show(kind settingKind, s setting, key string) {
	p.kind, p.title, p.key, p.about = kind, s.name, key, s.about
	p.choices, p.pick, p.top, p.text = nil, 0, 0, false
	p.pressing = false
	p.problem, p.note = "", ""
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
		return m.askLeave(func() tea.Cmd {
			m.writeKey(p, value)
			return nil
		})
	}
	m.writeKey(p, value)
	return nil
}

func (m *model) writeKey(p *settingsPanel, value string) {
	m.panel = p
	key, settings := p.key, m.cfg.Settings
	if value == keyDefault || value == "" {
		wrote := false
		m.saveInPanel(panelSaving, func(ctx context.Context) (err error) {
			wrote, err = settings.UnsetKey(ctx, key)
			return err
		}, func() {
			m.panelLeft(p)
			m.countUse(p.use)
			m.keyUnset(key, wrote)
		})
		return
	}
	literal := ""
	m.saveInPanel(keyChecking, func(ctx context.Context) (err error) {
		literal, err = settings.SetKey(ctx, key, value)
		return err
	}, func() {
		m.panelLeft(p)
		m.countUse(p.use)
		m.commitDone([]span{{key + " = " + m.reveal(literal), m.th.plain}, {", saved in the config file", m.th.muted}})
		m.useKey(key, literal)
	})
}

func (m *model) keyUnset(key string, wrote bool) {
	s, _ := settingOfKey(key, m.cfg.Provider)
	_, sessionOnly := m.sessionOnly[s.kind]
	switch {
	case wrote:
		m.commitDone([]span{{key, m.th.plain}, {" removed from the config file, so its default applies", m.th.muted}})
	case sessionOnly:
		m.commitDone([]span{{key, m.th.plain}, {" isn't set in the config file, so its default applies to this session again", m.th.muted}})
	default:
		m.commitInfo([]span{{key + " isn't set in the config file, so nothing was written", m.th.muted}})
	}
	if wrote || sessionOnly || key == autopilotKey || key == readOnlyKey {
		m.useKey(key, "false")
	}
}
