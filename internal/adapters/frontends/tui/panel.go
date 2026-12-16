package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	panelLabel      = 17
	panelRowsKeys   = "↑↓ to move · Return/Enter to change · Esc to close"
	panelListKeys   = "↑↓ to move · Return/Enter to choose · Esc to go back"
	panelPickKeys   = "↑↓ to move · Return/Enter to choose · Esc to close"
	panelSwitchKeys = "↑↓ to move · Return/Enter to switch · Esc to close"
	panelLimitKeys  = "Spending limit per run in US dollars, 0 for no limit · Return/Enter to save · Esc to go back"
	modelDefault    = "the model's default"
	thisSession     = ", this session only"
	limitFieldMax   = 32
	alreadyInUse    = " is already in use"
	savedForNew     = "saved for new sessions"
)

type Settings interface {
	File() string
	Limit() (string, error)
	SaveLimit(dollars string) (string, error)
	ValidLimit(dollars string) bool
	SaveEffort(level string) error
	SaveTheme(name string) error
	SaveNotify(setting string) error
}

type settingKind int

const (
	settingModel settingKind = iota
	settingEffort
	settingLimit
	settingTheme
	settingAutopilot
	settingNotify
	settingSession
)

var settingLabels = map[settingKind]string{
	settingModel:     "Model",
	settingEffort:    "Effort",
	settingLimit:     "Spending limit",
	settingTheme:     "Theme",
	settingAutopilot: "Autopilot",
	settingNotify:    "Notifications",
}

type settingRow struct {
	kind  settingKind
	value string
}

type settingChoice struct {
	value string
	cols  []string
}

type settingsPanel struct {
	limit   string
	row     int
	editing bool
	direct  bool
	kind    settingKind
	title   string
	note    string
	choices []settingChoice
	pick    int
	top     int
	field   lineField
	text    bool
	problem string
}

func (m *model) settingsCommand(args []string) {
	if len(args) != 0 {
		m.commitUsage("usage: /settings, with no arguments")
		return
	}
	if m.cfg.Settings == nil {
		m.commitUsage("/settings isn't available in this session")
		return
	}
	m.panel = &settingsPanel{limit: m.readLimit()}
}

func (m *model) openPicker(kind settingKind) {
	m.panel = &settingsPanel{direct: true}
	m.openSetting(kind)
	if !m.panel.editing {
		m.panel = nil
	}
}

func (m *model) listed(choices []settingChoice, value, what string) bool {
	if pickOf(choices, value) >= 0 {
		return true
	}
	names := make([]string, 0, len(choices))
	for _, c := range choices {
		if c.value != "" {
			names = append(names, m.reveal(c.value))
		}
	}
	text := fmt.Sprintf("%s %s isn't on the list; choose %s", what, m.reveal(value), orList(names))
	m.commitWrapped(span{glyphError + " ", m.th.danger.Bold(true)}, text, m.th.danger)
	return false
}

func orList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

func (m *model) settingRows() []settingRow {
	rows := []settingRow{{kind: settingModel, value: m.modelName(m.session.Info.Model)}}
	if m.cfg.Effort != nil {
		rows = append(rows, settingRow{kind: settingEffort, value: effortLabel(m.cfg.Effort.Effort())})
	}
	rows = append(rows, settingRow{kind: settingLimit, value: m.panel.limit})
	if m.cfg.Themes != nil {
		rows = append(rows, settingRow{kind: settingTheme, value: m.reveal(m.theme.Name())})
	}
	autopilot := "off"
	if m.autopilotOn {
		autopilot = "on"
	}
	rows = append(rows, settingRow{kind: settingAutopilot, value: autopilot + thisSession})
	if m.cfg.Notifier != nil {
		rows = append(rows, settingRow{kind: settingNotify, value: m.cfg.Notify.setting})
	}
	return rows
}

func (m *model) modelName(id string) string {
	for _, c := range m.cfg.Models {
		if c.ID == id {
			return m.reveal(c.Name)
		}
	}
	return m.reveal(id)
}

func effortLabel(level string) string {
	if level == "" {
		return modelDefault
	}
	return level
}

func (m *model) readLimit() string {
	saved, err := m.cfg.Settings.Limit()
	if err != nil {
		return "can't be read: " + m.sanitize(err.Error())
	}
	return dollarsPerRun(m.reveal(saved))
}

func dollarsPerRun(saved string) string {
	if strings.Trim(saved, "0.") == "" {
		return "no limit"
	}
	return "$" + saved + " per run"
}

func (m *model) panelKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	stroke := k.Keystroke()
	if p.editing {
		return m.panelEditKey(k)
	}
	rows := m.settingRows()
	switch stroke {
	case "esc", "ctrl+c":
		m.panel = nil
	case "up":
		p.row = (p.row + len(rows) - 1) % len(rows)
	case "down":
		p.row = (p.row + 1) % len(rows)
	case "enter":
		m.openSetting(rows[min(p.row, len(rows)-1)].kind)
	}
	return nil
}

func (m *model) openSetting(kind settingKind) {
	p := m.panel
	p.problem, p.note = "", ""
	p.choices, p.pick, p.top, p.text = nil, 0, 0, false
	p.kind, p.title = kind, settingLabels[kind]
	switch kind {
	case settingModel:
		p.choices, p.pick = m.modelChoices()
	case settingEffort:
		p.choices = m.effortChoices()
		p.pick = pickOf(p.choices, m.cfg.Effort.Effort())
	case settingTheme:
		choices, err := m.themeChoices()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		p.choices, p.pick = choices, pickOf(choices, m.theme.Name())
		p.note = "theme files go in " + shortPath(m.reveal(m.cfg.Themes.Folder()), m.home)
	case settingAutopilot:
		p.choices = []settingChoice{{value: "off", cols: []string{"off"}}, {value: "on", cols: []string{"on"}}}
		if m.autopilotOn {
			p.pick = 1
		}
	case settingNotify:
		p.choices = notifyChoices()
		p.pick = pickOf(p.choices, m.cfg.Notify.setting)
	case settingSession:
		mine, err := m.folderSessions()
		if err != nil {
			m.commitError("couldn't list the sessions: " + m.sanitize(err.Error()))
			return
		}
		shown := shortPath(m.reveal(m.session.Info.Root), m.home)
		if len(mine) == 0 {
			m.commitInfo([]span{{"no saved sessions in ", m.th.muted}, {shown, m.th.plain}})
			return
		}
		p.choices = m.sessionChoices(mine)
		p.pick = max(pickOf(p.choices, m.session.Info.ID), 0)
		p.title = "Sessions"
		p.note = "sessions started in " + shown
	case settingLimit:
		saved, err := m.cfg.Settings.Limit()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		p.text = true
		p.field = lineField{limit: limitFieldMax}
		p.field.set(m.reveal(saved))
	}
	p.editing = true
}

func (m *model) modelChoices() ([]settingChoice, int) {
	current := m.session.Info.Model
	choices := make([]settingChoice, 0, len(m.cfg.Models)+1)
	for _, c := range m.cfg.Models {
		choices = append(choices, settingChoice{value: c.ID, cols: []string{m.reveal(c.Name), m.reveal(c.About), m.reveal(c.Rates)}})
	}
	if pickOf(choices, current) < 0 {
		choices = append(choices, settingChoice{value: current, cols: []string{m.reveal(current)}})
	}
	return choices, pickOf(choices, current)
}

func (m *model) effortChoices() []settingChoice {
	choices := []settingChoice{{value: "", cols: []string{modelDefault}}}
	for _, level := range m.cfg.EffortLevels {
		choices = append(choices, settingChoice{value: level, cols: []string{level}})
	}
	return choices
}

func (m *model) themeChoices() ([]settingChoice, error) {
	themes, err := m.cfg.Themes.List()
	if err != nil {
		return nil, err
	}
	choices := make([]settingChoice, 0, len(themes))
	for _, t := range themes {
		choices = append(choices, settingChoice{value: t.Name, cols: []string{m.reveal(t.Name), m.themeAbout(t)}})
	}
	return choices, nil
}

func pickOf(choices []settingChoice, value string) int {
	for i, c := range choices {
		if c.value == value {
			return i
		}
	}
	return -1
}

func (m *model) panelEditKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	stroke := k.Keystroke()
	if stroke == "esc" || stroke == "ctrl+c" {
		m.panelDone()
		return nil
	}
	if p.text {
		if stroke != "enter" {
			p.field.key(k)
			m.limitEdited()
			return nil
		}
		m.applyLimit(strings.TrimSpace(p.field.text()))
		return nil
	}
	switch stroke {
	case "up":
		p.pick = (max(p.pick, 0) + len(p.choices) - 1) % len(p.choices)
	case "down":
		p.pick = (p.pick + 1) % len(p.choices)
	case "enter":
		if p.pick >= 0 {
			return m.applySetting(p.kind, p.choices[p.pick].value)
		}
	}
	return nil
}

func (m *model) limitEdited() {
	p := m.panel
	if p.problem != "" && m.cfg.Settings.ValidLimit(strings.TrimSpace(p.field.text())) {
		p.problem = ""
	}
}

func (m *model) applySetting(kind settingKind, value string) tea.Cmd {
	var err error
	switch kind {
	case settingModel:
		err = m.applyModel(value)
	case settingEffort:
		err = m.applyEffort(value)
	case settingTheme:
		err = m.applyTheme(value)
	case settingNotify:
		err = m.applyNotify(value)
	case settingAutopilot:
		m.panelDone()
		m.autopilotCommand([]string{value})
		return nil
	case settingSession:
		m.panelDone()
		return m.resumeCommand([]string{value})
	}
	if err != nil {
		m.panel.problem = m.sanitize(err.Error())
		return nil
	}
	m.panelDone()
	return nil
}

func (m *model) panelDone() {
	if m.panel.direct {
		m.panel = nil
		return
	}
	m.panel.editing, m.panel.problem = false, ""
}

func (m *model) applyModel(id string) error {
	if m.session.Model == nil || m.cfg.SaveModel == nil {
		return errors.New("the model can't be changed in this session")
	}
	when := " from the next request"
	if id == m.session.Info.Model && m.next == "" {
		when = alreadyInUse
	}
	if err := m.session.Model.SetModel(m.parent, id); err != nil {
		return fmt.Errorf("couldn't switch the model: %w", err)
	}
	m.session.Info.Model = id
	m.next = ""
	m.chosen = true
	if err := m.cfg.SaveModel(id); err != nil {
		m.commitWarning("model " + m.reveal(id) + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
		return nil
	}
	if when == alreadyInUse {
		m.commitInfo([]span{{"model ", m.th.muted}, {m.reveal(id), m.th.plain}, {" is already in use, and is the default for new sessions", m.th.muted}})
		return nil
	}
	m.commitDone([]span{{"model ", m.th.muted}, {m.reveal(id), m.th.plain}, {" from the next request, and the default for new sessions", m.th.muted}})
	return nil
}

func (m *model) applyEffort(level string) error {
	if m.cfg.Effort == nil || m.cfg.Settings == nil {
		return errors.New("the effort can't be changed in this session")
	}
	when := " from the next request"
	if level == m.cfg.Effort.Effort() {
		when = alreadyInUse
	}
	if err := m.cfg.Effort.SetEffort(level); err != nil {
		return fmt.Errorf("couldn't change the effort: %w", err)
	}
	shown := "effort " + effortLabel(level)
	if level == "" {
		shown = "effort: " + modelDefault
	}
	if err := m.cfg.Settings.SaveEffort(level); err != nil {
		m.commitWarning(m.reveal(shown) + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
		return nil
	}
	m.commitChoice(when, span{m.reveal(shown), m.th.plain}, span{savedLine(when), m.th.muted})
	return nil
}

func (m *model) commitChoice(when string, parts ...span) {
	if when == alreadyInUse {
		m.commitInfo(parts)
		return
	}
	m.commitDone(parts)
}

func savedLine(when string) string {
	if when == alreadyInUse {
		return when + ", and is " + savedForNew
	}
	return when + ", and " + savedForNew
}

func (m *model) applyLimit(text string) {
	saved, err := m.cfg.Settings.SaveLimit(text)
	if err != nil {
		m.panel.problem = m.sanitize(err.Error())
		return
	}
	m.panelDone()
	m.panel.limit = dollarsPerRun(m.reveal(saved))
	shown := "spending limit " + m.panel.limit
	if m.session.Limits != nil && m.cfg.Reload != nil {
		r, err := m.cfg.Reload()
		if err != nil {
			m.commitWarning(shown + " is saved, but it couldn't be applied to this session: " + m.sanitize(err.Error()))
			return
		}
		m.session.Limits.SetLimits(r.MaxOutputTokens, r.Limits)
		m.cfg.MaxRunCostMicroUSD = r.Limits.MaxRunCostMicroUSD
	}
	m.commitDone([]span{{shown, m.th.plain}, {" from the next request, and " + savedForNew, m.th.muted}})
}

func (m *model) applyTheme(name string) error {
	if m.cfg.Themes == nil || m.cfg.Settings == nil {
		return errors.New("the theme can't be changed in this session")
	}
	when := " now"
	if name == m.theme.Name() {
		when = alreadyInUse
	}
	t, err := m.cfg.Themes.Load(name)
	if err != nil {
		return err
	}
	m.setTheme(t)
	if err := m.cfg.Settings.SaveTheme(name); err != nil {
		m.commitWarning("theme " + m.reveal(name) + when + ", but it couldn't be saved: " + m.sanitize(err.Error()))
		return nil
	}
	m.commitChoice(when, span{"theme " + m.reveal(name), m.th.plain}, span{savedLine(when), m.th.muted})
	return nil
}

func (m *model) panelLines() []string {
	th := m.th
	p := m.panel
	var lines []string
	if !p.editing {
		rows := m.settingRows()
		p.row = min(p.row, len(rows)-1)
		lines = append(lines, fit(spans(span{"Settings", th.strong}, span{separator + "saved in ", th.muted}, span{shortPath(m.reveal(m.cfg.Settings.File()), m.home), th.muted}), m.width))
		for i, r := range rows {
			lead, style := span{"  ", th.plain}, th.plain
			if i == p.row {
				lead, style = span{glyphUser + " ", th.accent}, th.accent
			}
			label := settingLabels[r.kind]
			lines = append(lines, fit(spans(lead, span{label + strings.Repeat(" ", panelLabel-len(label)), style}, span{r.value, th.plain}), m.width))
		}
		return append(lines, th.muted.Render(fit(panelRowsKeys, m.width)))
	}
	if p.text {
		lines = append(lines, th.muted.Render(fit(panelLimitKeys, m.width)))
		lines = append(lines, spans(span{glyphUser + " ", th.accent})+p.field.view(m.width-2, th.plain.Reverse(true)))
	} else {
		keys := panelListKeys
		switch {
		case p.kind == settingSession:
			keys = panelSwitchKeys
		case p.direct:
			keys = panelPickKeys
		}
		lines = append(lines, fit(spans(span{p.title, th.strong}, span{separator + keys, th.muted}), m.width))
		lines = append(lines, m.visibleChoices(choiceRows(th, p.choices, p.pick, m.width))...)
		if p.note != "" {
			lines = append(lines, th.muted.Render(fit(p.note, m.width)))
		}
	}
	if p.problem != "" {
		lines = append(lines, spans(span{glyphError + " ", th.danger.Bold(true)}, span{fit(p.problem, m.width-2), th.danger}))
	}
	return lines
}

func (m *model) visibleChoices(rows []string) []string {
	p := m.panel
	room := m.approvalRoom() - 1
	if p.note != "" {
		room--
	}
	if p.problem != "" {
		room--
	}
	shown := min(len(rows), max(room, 1))
	pick := max(p.pick, 0)
	p.top = min(p.top, pick)
	if pick >= p.top+shown {
		p.top = pick - shown + 1
	}
	p.top = min(p.top, len(rows)-shown)
	return rows[p.top : p.top+shown]
}

func choiceRows(th theme, choices []settingChoice, pick, width int) []string {
	var widths []int
	for _, c := range choices {
		for i, col := range c.cols {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], cellWidth(col))
		}
	}
	rows := make([]string, 0, len(choices))
	for i, c := range choices {
		lead, style := span{"  ", th.plain}, th.plain
		if i == pick {
			lead, style = span{glyphUser + " ", th.accent}, th.accent
		}
		parts := []span{lead}
		for j, col := range c.cols {
			s := th.muted
			if j == 0 {
				s = style
			}
			pad := ""
			if j < len(c.cols)-1 {
				pad = strings.Repeat(" ", widths[j]-cellWidth(col)+3)
			}
			parts = append(parts, span{col + pad, s})
		}
		rows = append(rows, fit(spans(parts...), width))
	}
	return rows
}
