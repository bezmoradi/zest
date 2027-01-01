package tui

import (
	"slices"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	hooksNone      = "No hooks yet"
	hooksReadOnly  = "Read-only mode is on, so none of these run, before_tool guards included"
	hooksOrder     = "Each event's hooks run in this order, parallel ones next to each other at the same time"
	hookNotRunning = "doesn't run in this session"
	hookStillRuns  = "still runs in this session"
)

var hookEventAbout = map[agentdomain.HookEvent]string{
	agentdomain.HookTurnEnd:    "when the model finishes a run that used a tool",
	agentdomain.HookBeforeTool: "before each tool call",
	agentdomain.HookAfterTool:  "after each tool call that ran",
}

func (m *model) hooksCommand(args []string) {
	if len(args) > 0 {
		m.commitError("usage: `/hooks`, with no arguments")
		return
	}
	if m.cfg.Clean {
		m.commitNote("hooks are off for this run: Zest started with `--clean`", asDetail)
		return
	}
	m.openOrShow(m.hooksScreen, "open `/hooks` once it ends to add or remove a hook")
}

func (m *model) hooksScreen() listScreen {
	s := listScreen{actions: actions{}}
	s.rows = []screen.Record{{Name: addHookLabel, Action: s.actions.named("add", m.addHook)}}
	file, labels, err := m.cfg.Settings.Hooks()
	if err != nil {
		s.problem = m.errorText(err)
	}
	saved := entriesOf(hooksKey, labels)
	used := make([]bool, len(file))
	find := func(h agentdomain.Hook) int {
		for at, f := range file {
			if !used[at] && f.Same(h) {
				return at
			}
		}
		return -1
	}
	for _, event := range agentdomain.HookEvents {
		for _, h := range m.session.Hooks {
			if h.Event != event {
				continue
			}
			row := m.hookRow(h)
			if at := find(h); at >= 0 {
				used[at] = true
				row.Action = s.actions.named("remove", m.removeRow(saved[at]))
			} else {
				row.Text = append(row.Text, quiet(separator), value(screen.Warning, goneFromFile+", "+hookStillRuns))
				row.Action = s.actions.named("say", m.answerRow("The config file no longer has this hook. It "+hookStillRuns+" and stops after `/reload` or `/new`"))
			}
			s.rows = append(s.rows, row)
		}
		for at, h := range file {
			if used[at] || h.Event != event {
				continue
			}
			row := m.hookRow(h)
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, hookNotRunning))
			row.Action = s.actions.named("remove", m.removeRow(saved[at]))
			s.rows = append(s.rows, row)
		}
	}
	if len(s.rows) == 1 {
		s.facts = append(s.facts, details(hooksNone)...)
	} else {
		s.facts = append(s.facts, details(hooksOrder)...)
	}
	if m.readOnly {
		s.facts = append(s.facts, value(screen.Warning, hooksReadOnly))
	}
	s.facts = append(s.facts, details(m.savedIn()+appliesItself)...)
	return s
}

func (m *model) hookRow(h agentdomain.Hook) screen.Record {
	limits := "timeout " + agentdomain.FormatDuration(h.Timeout)
	if len(h.Tools) > 0 {
		limits += separator + "tools " + m.reveal(strings.Join(h.Tools, ", "))
	}
	if h.Parallel {
		limits += separator + "parallel"
	}
	return screen.Record{Group: string(h.Event), GroupNote: hookEventAbout[h.Event], Name: m.revealLine(h.Line()), Text: details(limits)}
}

func (m *model) hidesHook(run agentdomain.HookRun) bool {
	return m.cfg.Verbosity == VerbosityMinimal && run.NothingToSay()
}

func (m *model) commitHook(run agentdomain.HookRun) {
	m.commitLines(m.hookLines(run))
}

func (m *model) hookLines(run agentdomain.HookRun) func() []string {
	head := "hook " + string(run.Hook.Event) + ": " + m.revealLine(run.Hook.Line())
	status, how := m.sanitize(run.Summary()), asDone
	switch {
	case run.Status == agentdomain.HookFailed:
		how = asError
	case run.Status != agentdomain.HookPassed:
		how = asWarning
	}
	return func() []string {
		return append(callLines(m.th, m.width, hookCall, head, asDetail), m.outcomeLines(status, how)...)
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
	how := asDetail
	switch run.Status {
	case agentdomain.RunFailed, agentdomain.RunBlocked:
		how = asError
	case agentdomain.RunWarned:
		how = asWarning
	}
	m.commitCall(hookCall, m.sanitize(run.Line()), how)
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
	how := asDetail
	if line.Refused {
		how = asError
	}
	m.commitCall(hookCall, m.sanitize(line.Text), how)
}
