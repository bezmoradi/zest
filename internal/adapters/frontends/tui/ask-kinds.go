package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	autopilotAsksKey  = "permissions.autopilot_asks"
	askKindsTitle     = "Autopilot asks about"
	everyKindRow      = "all of them"
	everyKindAbout    = "Turn every kind on or off at once."
	turnAllOn         = "Turn all on"
	turnAllOff        = "Turn all off"
	turnOff           = "Turn off"
	noKindMeans       = "Autopilot then runs everything without asking: it can delete files outside the project, push code and change these rules, and `/undo` brings back only files in the project."
	rulesStillHold    = "Your ask and deny rules still hold, and a command they may cover asks."
	modelChangesRules = "The model can then change these rules itself."
)

func askKindsSummary(kinds asks.Set) string {
	switch len(kinds) {
	case 0:
		return "nothing"
	case len(asks.All()):
		return "everything"
	}
	return askKindsCount(kinds) + " kinds"
}

func askKindsCount(kinds asks.Set) string {
	return fmt.Sprintf("%d of %d", len(kinds), len(asks.All()))
}

func (m *model) savedRules(inUse permission.Rules) (permission.Rules, error) {
	saved, err := m.cfg.Settings.SavedRules()
	if err != nil {
		return inUse, err
	}
	return saved, nil
}

func (m *model) askKindRows(does actions, inUse, saved asks.Set, unread error) []screen.Record {
	rows := []screen.Record{{Name: everyKindRow, About: everyKindAbout, Action: does.named("turn every kind", m.turnEveryKindRow(saved))}}
	for _, kind := range asks.All() {
		on := saved.Has(kind)
		row := screen.Record{Name: kind.Name(), Values: []screen.Value{value(screen.Plain, onOff(on))}, Text: details(kind.Label()), About: kind.About(), Action: does.named("turn a kind", m.turnKindRow(kind, on))}
		if on != inUse.Has(kind) {
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, inUseOnReload))
		}
		rows = append(rows, row)
	}
	return m.answeringUnread(does, rows, unread)
}

func (m *model) askKindsScreen() listScreen {
	s := listScreen{actions: actions{}, safety: true}
	inUse := m.cfg.Permissions().rules()
	saved, err := m.savedRules(inUse)
	if err != nil {
		s.problem = m.errorText(err)
	}
	s.rows = m.askKindRows(s.actions, inUse.Kinds, saved.Kinds, err)
	s.facts = details(m.savedIn())
	return s
}

func (m *model) turnKindRow(kind asks.Kind, on bool) func() tea.Cmd {
	return func() tea.Cmd {
		m.askChoice(kind.Label(),
			way{name: onOff(false), enter: func() tea.Cmd {
				if on && kind == asks.ZestRules {
					m.askToConfirm("Stop asking about "+kind.Label()+"?", turnOff, func() { m.turnAskKind(kind.Name(), false) }, modelChangesRules)
					return nil
				}
				m.turnAskKind(kind.Name(), false)
				return nil
			}},
			way{name: onOff(true), enter: func() tea.Cmd {
				m.turnAskKind(kind.Name(), true)
				return nil
			}},
		)
		m.panel.facts = details(kind.About())
		if on {
			m.panel.pick = 1
		}
		return nil
	}
}

func (m *model) turnEveryKindRow(saved asks.Set) func() tea.Cmd {
	return func() tea.Cmd {
		m.askChoice(askKindsTitle+" "+askKindsSummary(saved),
			way{name: turnAllOn, enter: func() tea.Cmd {
				m.turnAskKind(asks.Every, true)
				return nil
			}},
			way{name: turnAllOff, enter: func() tea.Cmd {
				if len(saved) > 0 {
					m.askToConfirm(turnAllOff+"?", turnAllOff, func() { m.turnAskKind(asks.Every, false) }, noKindMeans, rulesStillHold)
					return nil
				}
				m.turnAskKind(asks.Every, false)
				return nil
			}},
		)
		return nil
	}
}

func (m *model) turnAskKind(name string, on bool) {
	settings, turned := m.cfg.Settings, AskKindTurned{}
	m.saveOnScreen(func(ctx context.Context) (err error) {
		turned, err = settings.TurnAskKind(ctx, name, on)
		return err
	}, func() {
		if !turned.Wrote {
			m.nothingWritten(turned.Said)
			return
		}
		m.entrySaved([]cell{{turned.Said, asValue}, {", saved in the config file", asDetail}}, "")
	})
}

func (m *model) autopilotLimits() (ofCommands, ofEdits string) {
	kinds := m.cfg.Permissions().Asks
	switch {
	case m.cfg.NoLimits():
		return noLimitsText, noLimitsText
	case len(kinds) == 0:
		return ", except for your ask and deny rules", ""
	}
	limits := ", except " + askKindsCount(kinds) + " kinds of action"
	return limits, limits
}
