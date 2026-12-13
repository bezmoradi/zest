package tui

import (
	"fmt"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	glyphHook  = "⚑"
	hooksNone  = "No hooks set: add a [[hooks]] entry to the config file, then /reload, and the next session (/new) runs it."
	hooksAbout = "turn_end runs when Claude finishes a reply and before_tool before each tool call, each event's hooks in this order. A change to the config file applies from the next session (/new) after /reload."
)

var hookEvents = []agentdomain.HookEvent{agentdomain.HookTurnEnd, agentdomain.HookBeforeTool}

func (m *model) hooksCommand(args []string) {
	if len(args) > 0 {
		m.commitUsage("usage: /hooks, with no arguments")
		return
	}
	if m.cfg.Clean {
		m.commitInfo([]span{{"hooks are off for this run: Zest started with --clean", m.th.muted}})
		return
	}
	file := []reportRow{{cols: []span{{"Config file", m.th.muted}}, value: []span{{shortPath(m.reveal(m.cfg.ConfigFile), m.home), m.th.plain}}}}
	if len(m.session.Hooks) == 0 {
		m.commitReport(report{heading: "Hooks", groups: [][]reportRow{file}, closing: hooksNone})
		return
	}
	var groups [][]reportRow
	for _, event := range hookEvents {
		var group []reportRow
		for _, h := range m.session.Hooks {
			if h.Event == event {
				group = append(group, m.hookRow(h))
			}
		}
		groups = append(groups, group)
	}
	m.commitReport(report{heading: "Hooks", groups: append(groups, file), closing: hooksAbout})
}

func (m *model) hookRow(h agentdomain.Hook) reportRow {
	return reportRow{
		cols: []span{{string(h.Event), m.th.accent}},
		value: []span{
			{m.reveal(h.Line()), m.th.plain},
			{separator + fmt.Sprintf("timeout %d s", int(h.Timeout.Seconds())), m.th.muted},
		},
	}
}

func (m *model) commitHook(run agentdomain.HookRun) {
	draw := m.hookLines(run)
	m.commit(func() string { return strings.Join(draw(), "\n") })
}

func (m *model) hookLines(run agentdomain.HookRun) func() []string {
	head := "hook " + string(run.Hook.Event) + ": " + m.reveal(run.Hook.Line())
	status := m.sanitize(run.Describe())
	return func() []string {
		th := m.th
		style := th.success
		switch {
		case run.Status == agentdomain.HookFailed:
			style = th.danger
		case run.Status != agentdomain.HookPassed:
			style = th.warning
		}
		lines := gutter(span{glyphHook + " ", th.muted}, "  ", wrapLines(head, m.width-2), th.muted)
		return append(lines, spans(span{"  " + glyphResult + " ", th.muted}, span{fit(status, m.width-4), style}))
	}
}
