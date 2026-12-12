package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	panelLabel     = 17
	panelRowsKeys  = "↑↓ to move · Return/Enter to change · Esc to close"
	panelListKeys  = "↑↓ to move · Return/Enter to choose · Esc to go back"
	panelLimitKeys = "Spending limit per run in US dollars, 0 for no limit · Return/Enter to save · Esc to go back"
	modelDefault   = "the model's default"
	thisSession    = ", this session only"
	limitFieldMax  = 32
)

type Settings interface {
	File() string
	Limit() (string, error)
	SaveLimit(dollars string) (string, error)
	ValidLimit(dollars string) bool
	SaveEffort(level string) error
	SaveTheme(name string) error
}

type settingKind int

const (
	settingModel settingKind = iota
	settingEffort
	settingLimit
	settingTheme
	settingEdits
)

type settingRow struct {
	kind  settingKind
	label string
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
	choices []settingChoice
	pick    int
	field   lineField
	text    bool
	problem string
}

func (m *model) settingsCommand(args []string) {
	if len(args) != 0 {
		m.commitInfo([]span{{"usage: /settings, with no arguments", m.th.danger}})
		return
	}
	if m.cfg.Settings == nil {
		m.commitInfo([]span{{"/settings isn't available in this session", m.th.danger}})
		return
	}
	m.panel = &settingsPanel{limit: m.readLimit()}
}

func (m *model) settingRows() []settingRow {
	rows := []settingRow{{kind: settingModel, label: "Model", value: m.modelName(m.session.Info.Model)}}
	if m.cfg.Effort != nil {
		rows = append(rows, settingRow{kind: settingEffort, label: "Effort", value: effortLabel(m.cfg.Effort.Effort())})
	}
	rows = append(rows, settingRow{kind: settingLimit, label: "Spending limit", value: m.panel.limit})
	if m.cfg.Themes != nil {
		rows = append(rows, settingRow{kind: settingTheme, label: "Theme", value: m.reveal(m.theme.Name())})
	}
	edits := "off"
	if m.editsOn {
		edits = "on"
	}
	return append(rows, settingRow{kind: settingEdits, label: "Accept edits", value: edits + thisSession})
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
		m.openSetting(rows[min(p.row, len(rows)-1)])
	}
	return nil
}

func (m *model) openSetting(row settingRow) {
	p := m.panel
	p.problem = ""
	p.choices, p.pick, p.text = nil, 0, false
	switch row.kind {
	case settingModel:
		p.choices, p.pick = m.modelChoices()
	case settingEffort:
		p.choices = []settingChoice{{value: "", cols: []string{modelDefault}}}
		for _, level := range m.cfg.EffortLevels {
			p.choices = append(p.choices, settingChoice{value: level, cols: []string{level}})
		}
		p.pick = pickOf(p.choices, m.cfg.Effort.Effort())
	case settingTheme:
		themes, err := m.cfg.Themes.List()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		for _, t := range themes {
			p.choices = append(p.choices, settingChoice{value: t.Name, cols: []string{m.reveal(t.Name)}})
		}
		p.pick = pickOf(p.choices, m.theme.Name())
	case settingEdits:
		p.choices = []settingChoice{{value: "off", cols: []string{"off"}}, {value: "on", cols: []string{"on"}}}
		if m.editsOn {
			p.pick = 1
		}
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
		p.editing, p.problem = false, ""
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
			m.applySetting(m.settingRows()[p.row].kind, p.choices[p.pick].value)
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

func (m *model) applySetting(kind settingKind, value string) {
	switch kind {
	case settingModel:
		m.applyModel(value)
	case settingEffort:
		m.applyEffort(value)
	case settingTheme:
		m.applyTheme(value)
	case settingEdits:
		m.panel.editing = false
		m.acceptEditsCommand([]string{value})
	}
}

func (m *model) panelDone() {
	m.panel.editing, m.panel.problem = false, ""
}

func (m *model) panelFailed(text string) {
	m.panel.problem = text
}

func (m *model) applyModel(id string) {
	if id == m.session.Info.Model {
		m.panelDone()
		return
	}
	if m.session.Model == nil || m.cfg.SaveModel == nil {
		m.panelFailed("the model can't be changed in this session")
		return
	}
	if err := m.session.Model.SetModel(m.parent, id); err != nil {
		m.panelFailed("couldn't switch the model: " + m.sanitize(err.Error()))
		return
	}
	m.session.Info.Model = id
	m.next = ""
	m.chosen = true
	m.panelDone()
	if _, err := m.cfg.SaveModel(id); err != nil {
		m.commitInfo([]span{{"model ", m.th.muted}, {m.reveal(id), m.th.plain}, {" from the next request, but it couldn't be saved: " + m.sanitize(err.Error()), m.th.danger}})
		return
	}
	m.commitInfo([]span{{"model ", m.th.muted}, {m.reveal(id), m.th.plain}, {" from the next request, and the default for new sessions", m.th.muted}})
}

func (m *model) applyEffort(level string) {
	if level == m.cfg.Effort.Effort() {
		m.panelDone()
		return
	}
	if err := m.cfg.Effort.SetEffort(level); err != nil {
		m.panelFailed("couldn't change the effort: " + m.sanitize(err.Error()))
		return
	}
	m.panelDone()
	shown := "effort " + effortLabel(level)
	if level == "" {
		shown = "effort: " + modelDefault
	}
	if err := m.cfg.Settings.SaveEffort(level); err != nil {
		m.commitInfo([]span{{m.reveal(shown) + " from the next request, but it couldn't be saved: " + m.sanitize(err.Error()), m.th.danger}})
		return
	}
	m.commitInfo([]span{{m.reveal(shown), m.th.plain}, {" from the next request, and saved for new sessions", m.th.muted}})
}

func (m *model) applyLimit(text string) {
	saved, err := m.cfg.Settings.SaveLimit(text)
	if err != nil {
		m.panelFailed(m.sanitize(err.Error()))
		return
	}
	m.panelDone()
	m.panel.limit = dollarsPerRun(m.reveal(saved))
	shown := "spending limit " + m.panel.limit
	if m.session.Limits != nil && m.cfg.Reload != nil {
		r, err := m.cfg.Reload()
		if err != nil {
			m.commitInfo([]span{{shown + " is saved, but it couldn't be applied to this session: " + m.sanitize(err.Error()), m.th.danger}})
			return
		}
		m.session.Limits.SetLimits(r.MaxOutputTokens, r.Limits)
	}
	m.commitInfo([]span{{shown, m.th.plain}, {" from the next request, and saved for new sessions", m.th.muted}})
}

func (m *model) applyTheme(name string) {
	if name == m.theme.Name() {
		m.panelDone()
		return
	}
	t, err := m.cfg.Themes.Load(name)
	if err != nil {
		m.panelFailed(m.sanitize(err.Error()))
		return
	}
	m.setTheme(t)
	m.panelDone()
	if err := m.cfg.Settings.SaveTheme(name); err != nil {
		m.commitInfo([]span{{"theme " + m.reveal(name) + " now, but it couldn't be saved: " + m.sanitize(err.Error()), m.th.danger}})
		return
	}
	m.commitInfo([]span{{"theme " + m.reveal(name), m.th.plain}, {" now, and saved for new sessions", m.th.muted}})
}

func (m *model) panelLines() []string {
	th := m.th
	p := m.panel
	rows := m.settingRows()
	p.row = min(p.row, len(rows)-1)
	var lines []string
	if !p.editing {
		lines = append(lines, fit(spans(span{"Settings", th.strong}, span{separator + "saved in ", th.muted}, span{shortPath(m.reveal(m.cfg.Settings.File()), m.home), th.muted}), m.width))
		for i, r := range rows {
			lead, style := span{"  ", th.plain}, th.plain
			if i == p.row {
				lead, style = span{glyphUser + " ", th.accent}, th.accent
			}
			lines = append(lines, fit(spans(lead, span{r.label + strings.Repeat(" ", panelLabel-len(r.label)), style}, span{r.value, th.plain}), m.width))
		}
		return append(lines, th.muted.Render(fit(panelRowsKeys, m.width)))
	}
	row := rows[p.row]
	if p.text {
		lines = append(lines, th.muted.Render(fit(panelLimitKeys, m.width)))
		lines = append(lines, spans(span{glyphUser + " ", th.accent})+p.field.view(m.width-2, th.plain.Reverse(true)))
	} else {
		lines = append(lines, fit(spans(span{row.label, th.strong}, span{separator + panelListKeys, th.muted}), m.width))
		lines = append(lines, choiceRows(th, p.choices, p.pick, m.width)...)
	}
	if p.problem != "" {
		lines = append(lines, spans(span{glyphError + " ", th.danger.Bold(true)}, span{fit(p.problem, m.width-2), th.danger}))
	}
	return lines
}

func choiceRows(th theme, choices []settingChoice, pick, width int) []string {
	var widths []int
	for _, c := range choices {
		for i, col := range c.cols {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], ansi.StringWidth(col))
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
				pad = strings.Repeat(" ", widths[j]-ansi.StringWidth(col)+3)
			}
			parts = append(parts, span{col + pad, s})
		}
		rows = append(rows, fit(spans(parts...), width))
	}
	return rows
}
