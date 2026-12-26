package tui

import (
	"context"
	"strconv"
	"strings"
)

const (
	ruleAdd          = "\x00add"
	ruleRemove       = "remove"
	ruleKeep         = "keep"
	cancelLabel      = "Cancel"
	removeLabel      = "Remove"
	rulesTitle       = "Edit rules"
	hooksTitle       = "Edit hooks"
	addRuleLabel     = "Add a rule"
	addHookLabel     = "Add a hook"
	ruleFieldMax     = 4096
	panelRuleText    = "A command, such as npm test, or npm * for every npm command · Enter to go on · Esc to go back"
	panelHookText    = `A TOML inline table, such as {event = "turn_end", command = ["make", "check"]} · Enter to save · Esc to go back`
	editsNote        = "saved in the config file, then reloaded as /reload does"
	hooksKey         = "hooks"
	permissionPrefix = "permissions."
)

var (
	ruleLists = []string{"allow", "deny", "ask"}
	ruleKeys  = []string{"permissions.allow", "permissions.deny", "permissions.ask", "permissions.allow_mcp_tools", "permissions.allow_extension_tools"}
	ruleNames = map[string]string{"permissions.allow": "allow", "permissions.deny": "deny", "permissions.ask": "ask", "permissions.allow_mcp_tools": "mcp", "permissions.allow_extension_tools": "extension"}
)

type ruleEntry struct {
	key   string
	index int
	label string
}

func (m *model) openRules(hooks bool) {
	if m.cfg.Settings == nil || m.run != nil {
		return
	}
	m.panel = &settingsPanel{direct: true, editing: true}
	m.listRules(hooks)
}

func (m *model) listRules(hooks bool) {
	p := m.panel
	keys, title, add := ruleKeys, rulesTitle, addRuleLabel
	if hooks {
		keys, title, add = []string{hooksKey}, hooksTitle, addHookLabel
	}
	p.kind, p.title, p.text, p.problem, p.top, p.key = settingRules, title, false, "", 0, ""
	p.hooks = hooks
	p.rules = nil
	p.choices = []settingChoice{{value: ruleAdd, cols: []string{add}}}
	for _, key := range keys {
		labels, err := m.cfg.Settings.ListEntries(key)
		if err != nil {
			p.problem = m.sanitize(err.Error())
			continue
		}
		for i, label := range labels {
			p.rules = append(p.rules, ruleEntry{key: key, index: i + 1, label: label})
			name := ruleNames[key]
			if hooks {
				name = "hook"
			}
			p.choices = append(p.choices, settingChoice{value: strconv.Itoa(len(p.rules) - 1), cols: []string{name, m.reveal(label)}})
		}
	}
	p.pick = 0
	p.note = "Enter on an entry removes it after asking; " + editsNote
}

func (m *model) ruleChosen(value string) {
	p := m.panel
	switch p.kind {
	case settingRules:
		if value == ruleAdd {
			p.kind, p.text, p.problem, p.note = settingRuleText, true, "", ""
			p.title = addRuleLabel
			if p.hooks {
				p.title = addHookLabel
			}
			p.field = lineField{limit: ruleFieldMax}
			return
		}
		at, err := strconv.Atoi(value)
		if err != nil || at < 0 || at >= len(p.rules) {
			return
		}
		r := p.rules[at]
		p.key = strconv.Itoa(at)
		p.kind, p.title, p.note = settingRuleRemove, "Remove "+m.reveal(r.label)+" from "+r.key+"?", ""
		p.choices = []settingChoice{{value: ruleKeep, cols: []string{cancelLabel}}, {value: ruleRemove, cols: []string{removeLabel}}}
		p.pick = 0
	case settingRuleList:
		m.saveRule(permissionPrefix+value, p.key)
	case settingRuleRemove:
		if value != ruleRemove {
			m.listRules(p.hooks)
			return
		}
		at, err := strconv.Atoi(p.key)
		if err != nil || at < 0 || at >= len(p.rules) {
			return
		}
		r := p.rules[at]
		settings, removed := m.cfg.Settings, ""
		m.saveInPanel(panelSaving, func(ctx context.Context) (err error) {
			removed, err = settings.RemoveEntry(ctx, r.key, strconv.Itoa(r.index))
			return err
		}, func() {
			m.rulesChanged(p, []span{{"removed ", m.th.muted}, {m.reveal(removed), m.th.plain}, {" from " + r.key, m.th.muted}}, "")
		})
	}
}

func (m *model) ruleTyped(text string) {
	p := m.panel
	if text == "" {
		return
	}
	if p.hooks {
		m.saveRule(hooksKey, text)
		return
	}
	p.key, p.kind, p.text, p.problem = text, settingRuleList, false, ""
	p.title = "Add " + m.reveal(text) + " to"
	p.choices = nil
	for _, list := range ruleLists {
		p.choices = append(p.choices, settingChoice{value: list, cols: []string{list, ruleAbout[list]}})
	}
	p.pick = 0
}

var ruleAbout = map[string]string{
	"allow": "runs without asking",
	"deny":  "never runs",
	"ask":   "asks even under autopilot",
}

func (m *model) saveRule(key, value string) {
	p, settings := m.panel, m.cfg.Settings
	added, warning := "", ""
	m.saveInPanel(panelSaving, func(ctx context.Context) (err error) {
		added, warning, err = settings.AddEntry(ctx, key, value)
		return err
	}, func() {
		m.rulesChanged(p, []span{{"added ", m.th.muted}, {m.reveal(added), m.th.plain}, {" to " + key, m.th.muted}}, m.reveal(warning))
	})
}

func (m *model) rulesChanged(p *settingsPanel, line []span, warning string) {
	if m.panel == p {
		m.panel = nil
	}
	m.commitDone(line)
	if warning != "" {
		m.commitWarning(warning)
	}
	if m.noteSaved("") {
		m.sayKeyUse(keyUse{})
		return
	}
	if m.cfg.Reload != nil {
		m.reloadCommand(nil)
	}
}

func (m *model) rulesKey(stroke string) bool {
	p := m.panel
	switch p.kind {
	case settingRules:
		if stroke == "esc" || stroke == "ctrl+c" {
			m.panel = nil
			return true
		}
	case settingRuleText, settingRuleList, settingRuleRemove:
		switch stroke {
		case "esc", "ctrl+c":
			m.listRules(p.hooks)
			return true
		case "left":
			if !p.text {
				m.listRules(p.hooks)
				return true
			}
		case "enter":
			if p.text {
				m.ruleTyped(strings.TrimSpace(p.field.text()))
				return true
			}
		}
	}
	return false
}

func ruleKind(kind settingKind) bool {
	return kind == settingRules || kind == settingRuleText || kind == settingRuleList || kind == settingRuleRemove
}
