package tui

import (
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const glyphHook = "⚑"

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
