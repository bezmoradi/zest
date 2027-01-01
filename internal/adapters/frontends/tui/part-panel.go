package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	cancelLabel   = "Cancel"
	panelTextMax  = 4096
	inUseOnReload = "applies after `/reload`"
)

type listScreen struct {
	rows    []screen.Record
	actions actions
	facts   []screen.Value
	problem string
	safety  bool
}

func (m *model) openScreen(draw func() listScreen) {
	m.openInPanel(func() { m.showScreen(draw) })
}

func (m *model) showScreen(draw func() listScreen) {
	p := m.panel
	p.screen, p.back, p.chosen, p.top = draw, 0, screen.Record{}, 0
	m.drawScreen()
}

func (m *model) drawScreen() {
	p := m.panel
	s := p.screen()
	p.kind, p.editing, p.title, p.text, p.note, p.answer, p.problem = settingScreen, true, p.name, false, "", "", s.problem
	p.facts, p.actions, p.safety = s.facts, s.actions, s.safety
	p.choices = nil
	for _, row := range s.rows {
		p.choices = append(p.choices, settingChoice{row: row})
	}
	p.pick = p.rowChosen()
}

func (p *settingsPanel) rowChosen() int {
	at := min(p.back, len(p.choices)-1)
	chosen := func(c settingChoice) bool { return c.row.Group == p.chosen.Group && c.row.Name == p.chosen.Name }
	if at < 0 || chosen(p.choices[at]) {
		return at
	}
	if moved := slices.IndexFunc(p.choices, chosen); moved >= 0 {
		return moved
	}
	return at
}

type way struct {
	name  string
	text  []screen.Value
	enter func() tea.Cmd
}

func (m *model) askChoice(title string, ways ...way) {
	p := m.panel
	p.kind, p.title, p.text, p.answer, p.problem = settingScreenChoice, title, false, "", ""
	p.facts, p.choices, p.actions = nil, nil, actions{}
	for _, w := range ways {
		p.choices = append(p.choices, settingChoice{row: screen.Record{Name: w.name, Text: w.text, Action: p.actions.named("choose", w.enter)}})
	}
	p.pick, p.top = 0, 0
}

func (m *model) askToConfirm(title, yes string, confirmed func(), facts ...string) {
	m.askChoice(title,
		way{name: cancelLabel, enter: func() tea.Cmd {
			m.drawScreen()
			return nil
		}},
		way{name: yes, enter: func() tea.Cmd {
			confirmed()
			return nil
		}},
	)
	m.panel.facts = details(facts...)
}

func (m *model) askText(title, keys string, entered func(text string)) {
	p := m.panel
	p.kind, p.title, p.asks, p.text, p.answer, p.problem = settingScreenText, title, keys, true, "", ""
	p.facts, p.entered, p.blank = nil, entered, false
	p.field = lineField{limit: panelTextMax}
}

func (m *model) askValue(title, keys, value string, entered func(text string)) {
	m.askText(title, keys, entered)
	m.panel.blank = true
	m.panel.field.set(value)
}

func (m *model) answerRow(text string) func() tea.Cmd {
	return func() tea.Cmd {
		m.panel.answer = text
		return nil
	}
}

func (m *model) saveOnScreen(work func(ctx context.Context) error, done func()) {
	p := m.panel
	m.saveInPanel(keysSaving, work, func() {
		done()
		m.redrawScreen(p)
	})
}

func (m *model) redrawScreen(p *settingsPanel) {
	if m.panel == p {
		m.drawScreen()
	}
}

func (m *model) screenKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	stroke := strokeOf(k)
	leaves := stroke == "esc" || stroke == "ctrl+c" || stroke == "left" && p.kind == settingScreen && !p.direct
	switch {
	case leaves && p.kind == settingScreen:
		p.screen = nil
		m.panelDone()
		return nil
	case leaves, stroke == "left" && p.kind == settingScreenChoice:
		m.drawScreen()
		return nil
	case p.text && stroke == "enter":
		if text := strings.TrimSpace(p.field.text()); text != "" || p.blank {
			p.entered(text)
		}
		return nil
	case p.text:
		p.field.key(k)
		return nil
	case p.factKey(stroke):
		return nil
	case len(p.choices) == 0:
		return nil
	case stroke == "enter":
		p.answer, p.problem = "", ""
		if p.kind == settingScreen {
			p.back, p.chosen = p.pick, p.choices[p.pick].row
		}
		return p.actions[p.choices[p.pick].row.Action]()
	}
	if pick, ok := moved(stroke, p.pick, len(p.choices)); ok {
		p.pick, p.answer, p.problem = pick, "", ""
	}
	return nil
}

func (m *model) openOrShow(screen func() listScreen, later string) {
	if m.run == nil {
		m.openScreen(screen)
		return
	}
	s := screen()
	s.rows = s.rows[1:]
	m.commitToLookAt(s, later)
}

func (m *model) commitToLookAt(s listScreen, later string) {
	if s.problem != "" {
		s.facts = append(s.facts, value(screen.Failure, s.problem))
	}
	s.facts = append(s.facts, value(screen.Warning, "A run is in progress: "+later))
	m.commitScreen(s)
}

func (m *model) commitScreen(s listScreen) {
	r := screen.Report{Safety: s.safety}
	for _, row := range s.rows {
		last := len(r.Groups) - 1
		if last < 0 || r.Groups[last].Title != row.Group {
			r.Groups = append(r.Groups, screen.ReportGroup{Title: row.Group, Note: row.GroupNote})
			last++
		}
		r.Groups[last].Records = append(r.Groups[last].Records, row)
	}
	var facts screen.ReportGroup
	for _, fact := range s.facts {
		facts.Records = append(facts.Records, screen.Record{Text: []screen.Value{fact}})
	}
	r.Groups = append(r.Groups, facts)
	m.commitReport(r)
}
