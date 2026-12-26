package tui

import (
	"slices"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	glyphHook     = "⚑"
	hooksNone     = "No hooks set: add a [[hooks]] entry to the config file, then /reload, and the next session (/new) runs it."
	hooksReadOnly = "Read-only mode is on, so none of these run, before_tool guards included"
	hooksAbout    = "turn_end runs when the model finishes a run that used a tool, before_tool before each tool call and after_tool after each call that ran, each event's hooks in this order, parallel ones next to each other at the same time. A config file change applies from the next session (/new) after /reload."
)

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
		m.openRules(true)
		return
	}
	var groups [][]reportRow
	for _, event := range agentdomain.HookEvents {
		var group []reportRow
		for _, h := range m.session.Hooks {
			if h.Event == event {
				group = append(group, m.hookRow(h))
			}
		}
		groups = append(groups, group)
	}
	closing := hooksAbout
	if m.readOnly {
		closing = hooksReadOnly
	}
	m.commitReport(report{heading: "Hooks", groups: append(groups, file), closing: closing})
	m.openRules(true)
}

func (m *model) hookRow(h agentdomain.Hook) reportRow {
	value := []span{
		{m.revealLine(h.Line()), m.th.plain},
		{separator + "timeout " + agentdomain.FormatDuration(h.Timeout), m.th.muted},
	}
	if len(h.Tools) > 0 {
		value = append(value, span{separator + "tools " + m.reveal(strings.Join(h.Tools, ", ")), m.th.muted})
	}
	if h.Parallel {
		value = append(value, span{separator + "parallel", m.th.muted})
	}
	return reportRow{cols: []span{{string(h.Event), m.th.accentRegular}}, value: value}
}

func (m *model) hidesHook(run agentdomain.HookRun) bool {
	return m.cfg.Verbosity == VerbosityMinimal && run.Status == agentdomain.HookPassed && run.IgnoredDecision() == ""
}

func (m *model) commitHook(run agentdomain.HookRun) {
	draw := m.hookLines(run)
	m.commit(func() string { return strings.Join(draw(), "\n") })
}

func (m *model) hookLines(run agentdomain.HookRun) func() []string {
	head := "hook " + string(run.Hook.Event) + ": " + m.revealLine(run.Hook.Line())
	status := m.sanitize(run.Summary())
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
		return append(lines, gutter(span{"  " + glyphResult + " ", th.muted}, "    ", wrapLines(status, m.width-4), style)...)
	}
}

func (m *model) commitExtensionRun(run agentdomain.ExtensionRun) {
	if !run.Drawn() {
		return
	}
	m.showCall(run.CallID)
	if run.Status == agentdomain.RunBlocked {
		m.blockedCalls[run.CallID] = true
	}
	text := m.sanitize(run.Line())
	m.commit(func() string {
		th := m.th
		style := th.muted
		switch run.Status {
		case agentdomain.RunFailed, agentdomain.RunBlocked:
			style = th.danger
		case agentdomain.RunWarned:
			style = th.warning
		}
		return strings.Join(gutter(span{glyphHook + " ", style}, "  ", wrapLines(text, m.width-2), style), "\n")
	})
}

func (m *model) hookEnded(h agentdomain.Hook) {
	if m.run == nil {
		return
	}
	at := slices.IndexFunc(m.run.hooks, func(running agentdomain.Hook) bool {
		return running.Event == h.Event && slices.Equal(running.Command, h.Command)
	})
	if at >= 0 {
		m.run.hooks = slices.Delete(m.run.hooks, at, at+1)
	}
}

func (m *model) commitDoorUse(line agentdomain.DoorLine) {
	text := m.sanitize(line.Text)
	m.commit(func() string {
		style := m.th.muted
		if line.Refused {
			style = m.th.danger
		}
		return strings.Join(gutter(span{glyphHook + " ", style}, "  ", wrapLines(text, m.width-2), style), "\n")
	})
}
