package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type Drawers interface {
	Draws(tool string) bool
	View(v screen.Viewed) []screen.Record
	Look(q screen.LookQuestion) screen.AnswerLook
	Commands() []screen.OtherCommand
	Open(ctx context.Context, q screen.CommandQuestion) (screen.CommandReply, error)
	Signs() []screen.OtherSign
	Suggest(ctx context.Context, q screen.SuggestQuestion) []screen.Suggestion
	Notices() []string
	Runs() []screen.OtherRuns
}

type resultView struct {
	asks    screen.Viewed
	used    bool
	decided bool
	records []screen.Record
}

type otherViews struct {
	calls   map[string]screen.Viewed
	drawing *resultView
}

type viewedMsg struct {
	view    *resultView
	records []screen.Record
}

func (m *model) onMainEvent(ev agentdomain.Event) tea.Cmd {
	if ev.ParentCallID != "" {
		return m.onEvent(ev)
	}
	switch ev.Kind {
	case agentdomain.EventActionRequested:
		m.noteViewed(ev.CallID, ev.Action)
	case agentdomain.EventActionResult:
		return m.withView(ev)
	}
	return m.onEvent(ev)
}

func (m *model) noteViewed(callID string, a permission.Action) {
	input, drawn := agentdomain.ViewedInput(a)
	if !drawn || !m.cfg.Drawers.Draws(a.Tool) {
		return
	}
	if m.views.calls == nil {
		m.views.calls = map[string]screen.Viewed{}
	}
	m.views.calls[callID] = screen.Viewed{Session: m.session.Info.ID, Root: m.session.Info.Root, ReadOnly: m.readOnly, CallID: callID, Tool: a.Tool, Input: input}
}

func (m *model) withView(ev agentdomain.Event) tea.Cmd {
	asks, noted := m.views.calls[ev.CallID]
	delete(m.views.calls, ev.CallID)
	state, ran := ev.Outcome.ViewedState()
	if !noted || !ran || !m.cfg.Drawers.Draws(asks.Tool) {
		return m.onEvent(ev)
	}
	o := ev.Outcome
	asks.State, asks.HasExitCode, asks.ExitCode, asks.Text = screen.State(state), o.HasExitCode, o.ExitCode, o.OwnContent()
	view := &resultView{asks: asks}
	m.views.drawing = view
	cmd := m.onEvent(ev)
	m.views.drawing = nil
	if !view.used {
		return cmd
	}
	return tea.Batch(cmd, func() tea.Msg { return viewedMsg{view: view, records: m.cfg.Drawers.View(asks)} })
}

func (m *model) takeDrawing() *resultView {
	view := m.views.drawing
	if view == nil || view.used {
		return nil
	}
	view.used = true
	return view
}

func (m *model) onViewed(msg viewedMsg) {
	if !msg.view.decided {
		msg.view.decided, msg.view.records = true, msg.records
	}
	m.sayDrawn()
}

func (m *model) sayDrawn() {
	for _, text := range m.cfg.Drawers.Notices() {
		m.commitNotice(agentdomain.Notice{Text: text, Own: []string{"`/reload`", "`/extensions`"}})
	}
}

func (m *model) keepOwnViews() {
	for _, message := range m.queue {
		if message.waits() {
			message.view.decided = true
		}
	}
}
