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
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	keyDefault      = "\x00default"
	keyFieldMax     = 2048
	panelKeyText    = keysSave + ", an empty value goes back to the default"
	panelTypedStop  = "stopped; nothing was written"
	isNotSet        = " isn't set in the config file"
	keyDefaultLabel = "default"
	keyChecking     = "checking that it works" + separator + keysStop
	headersByHand   = "their values are secrets, so edit " + telemetryHeadersKey + " in the config file by hand"
	cantBeRead      = "can't be read"
	settingOn       = "on"
	settingOff      = "off"
	nowPrefix       = "now "
	savedPrefix     = "saved: "
	defaultPrefix   = "default: "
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
	State KeyState
}

type KeyState int

const (
	KeyDefault KeyState = iota
	KeySaved
	KeyFromVariable
)

func (m *model) valueShown(s setting, k ConfigKey) string {
	switch {
	case k.Value == "" && s.empty != "":
		return s.empty
	case k.Value == "":
		return m.sanitize(k.Note)
	case k.Value == "0" && s.zero != "":
		return s.zero
	case s.key == modelKey, s.key == exploreModelKey, s.key == builderModelKey:
		return m.modelName(k.Value)
	case s.key == screen.KeyOfCommands:
		return m.reveal(screen.ShownKey(k.Value))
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

func (m *model) keyChoices(s setting, saved string) []settingChoice {
	if isHelperModel(s.key) && m.providerWaiting() == "" {
		return m.helperChoices(s, saved)
	}
	values := m.cfg.Settings.KeyChoices(s.keyFor(m.cfg.Provider))
	choices := make([]settingChoice, 0, len(values)+1)
	for _, value := range values {
		choices = append(choices, choiceOf(value, m.reveal(switchWord(value))))
	}
	if slices.Equal(values, []string{"true", "false"}) {
		slices.Reverse(choices)
	}
	return choices
}

func defaultNamed(value string) string {
	return keyDefaultLabel + separator + value
}

func (m *model) addDefault(s setting) {
	p, label := m.panel, keyDefaultLabel
	if pickOf(p.choices, keyDefaultLabel) >= 0 {
		return
	}
	if k, err := m.cfg.Settings.DefaultOf(s.keyFor(m.cfg.Provider)); err != nil {
		p.problem = m.errorText(err)
	} else {
		label = defaultNamed(m.valueShown(s, k))
	}
	choice := choiceOf(keyDefault, label)
	choice.search = strings.ToLower(label)
	p.choices = append(p.choices, choice)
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
		p.note = m.keyNote(s, k) + "; " + headersByHand
		return
	}
	if s.key == screen.KeyOfCommands {
		m.askShortcut()
		return
	}
	if p.choices = m.keyChoices(s, k.Value); len(p.choices) == 0 {
		if shown := m.valueShown(s, k); shown != k.Value {
			p.note = m.keyNote(s, k)
		}
		if k.Value != "" && k.Note != "" {
			p.note = strings.TrimSpace(p.note + " (" + m.sanitize(k.Note) + ")")
		}
		if isHelperModel(s.key) {
			p.note = m.providerWaiting()
		}
		p.text, p.asks = true, s.unit.asks()
		p.field = lineField{limit: keyFieldMax}
		p.field.set(m.typable(k.Value))
		return
	}
	if isHelperModel(s.key) {
		m.wantsModels = true
	}
	m.addDefault(s)
	if p.pick = pickOf(p.choices, k.Value); p.pick < 0 {
		p.pick = len(p.choices) - 1
	}
	p.noteValue(m.valueShown(s, k), m.keyNote(s, k))
	if p.listsModels() {
		p.find = filterOf(p.choices)
	}
}

func (p *settingsPanel) noteValue(value, note string) {
	if p.pick >= 0 && slices.Contains([]string{value, defaultNamed(value)}, p.choices[p.pick].row.Name) {
		return
	}
	if p.note != "" {
		note += separator + p.note
	}
	p.note = note
}

func (p *settingsPanel) noteNow(value string) {
	p.noteValue(value, nowPrefix+value)
}

func (m *model) keyNote(s setting, k ConfigKey) string {
	shown := m.valueShown(s, k)
	switch {
	case shown == notSet || k.Value == "" && s.empty == "":
		return shown
	case k.State == KeySaved:
		return savedPrefix + shown
	case k.State == KeyDefault:
		return defaultPrefix + shown
	}
	return shown
}

func (m *model) fieldNote() string {
	p := m.panel
	k := p.values[p.key]
	s, _ := settingOfKey(p.key, m.cfg.Provider)
	shown := m.valueShown(s, k)
	if p.stopSaving != nil || shown != k.Value || cellWidth(shown) < m.width-len(belowMark) {
		return p.note
	}
	return strings.TrimSpace(m.keyNote(s, k) + " " + p.note)
}

func (p *settingsPanel) show(kind settingKind, s setting, key string) {
	p.kind, p.key = kind, key
	if !p.direct {
		p.name = s.name
	}
	p.title = p.name
	p.choices, p.pick, p.top, p.text = nil, 0, 0, false
	p.pressing = false
	p.problem, p.note, p.find = "", "", nil
}

func (m *model) saveKey(value string) tea.Cmd {
	p := m.panel
	key := p.key
	if m.waitsForRun(key) {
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
		var done KeyUnset
		m.saveInPanel(keysSaving, func(ctx context.Context) (err error) {
			done, err = settings.UnsetKey(ctx, key)
			return err
		}, func() {
			m.panelLeft(p)
			m.keyUnset(key, done)
			m.countUse(p.use)
		})
		return
	}
	saved := ""
	m.saveInPanel(keyChecking, func(ctx context.Context) (err error) {
		saved, err = settings.SetKey(ctx, key, value)
		return err
	}, func() {
		m.panelLeft(p)
		m.commitDone(m.valueWritten(key, saved))
		m.useKey(key, saved)
		m.countUse(p.use)
	})
}

func (m *model) valueWritten(key, value string) []cell {
	s, _ := settingOfKey(key, m.cfg.Provider)
	return written(s.name, m.valueShown(s, ConfigKey{Value: value, State: KeySaved}))
}

func written(name, value string) []cell {
	return []cell{{name + ": " + value, asValue | exact}, {", saved in the config file", asDetail}}
}

func valueRemoved(name string) []cell {
	return []cell{{name, asValue}, {" removed from the config file, so its default applies", asDetail}}
}

func (m *model) keyUnset(key string, done KeyUnset) {
	s, _ := settingOfKey(key, m.cfg.Provider)
	usedHere := done.Used || m.cfg.SessionOnly.has(s.kind)
	switch {
	case done.Wrote:
		m.commitDone(valueRemoved(s.name))
	case usedHere:
		m.commitDone([]cell{{s.name, asValue}, {isNotSet + ", so its default applies to this session again", asDetail}})
	default:
		m.commitNote(s.name+isNotSet+", so nothing was written", asDetail)
	}
	if done.Wrote || usedHere || key == autopilotKey || key == readOnlyKey {
		m.useKey(key, "false")
	}
}
