package tui

import (
	"fmt"
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	shellsNone  = "No background shells: the model starts one with bash's background option, for a command that keeps running, such as a dev server."
	shellsAbout = "/shells stop <id> stops one; Zest stops them all when the session ends."
)

type BackgroundShell struct {
	ID      string
	Command string
	Started time.Time
	Running bool
	End     string
}

type StoppedShell struct {
	AlreadyEnded bool
	End          string
}

type BackgroundShells interface {
	List() []BackgroundShell
	Stop(id string) (StoppedShell, error)
	StopAll()
}

func (m *model) runningShells() int {
	if m.cfg.Shells == nil {
		return 0
	}
	n := 0
	for _, s := range m.cfg.Shells.List() {
		if s.Running {
			n++
		}
	}
	return n
}

func (m *model) shellsItem() string {
	switch n := m.runningShells(); n {
	case 0:
		return ""
	case 1:
		return "1 shell"
	default:
		return fmt.Sprintf("%d shells", n)
	}
}

func (m *model) shellsCommand(args []string) {
	if m.cfg.Shells == nil {
		m.commitInfo([]span{{"background shells are off for this run: they don't run under --isolate", m.th.muted}})
		return
	}
	switch {
	case len(args) == 0:
		m.listShells()
	case len(args) == 2 && args[0] == "stop":
		m.stopShell(args[1])
	default:
		m.commitUsage("usage: /shells, or /shells stop <id>")
	}
}

func (m *model) listShells() {
	shells := m.cfg.Shells.List()
	if len(shells) == 0 {
		m.commitReport(report{heading: "Background shells", closing: shellsNone})
		return
	}
	var rows []reportRow
	for _, s := range shells {
		state := "running" + separator + elapsedSince(s.Started)
		style := m.th.success
		if !s.Running {
			state, style = m.sanitize(s.End), m.th.muted
		}
		command, _, _ := strings.Cut(m.reveal(s.Command), "\n")
		rows = append(rows, reportRow{
			cols:  []span{{s.ID, m.th.accentRegular}, {state, style}},
			value: []span{{command, m.th.plain}},
		})
	}
	m.commitReport(report{heading: "Background shells", groups: [][]reportRow{rows}, closing: shellsAbout})
}

func (m *model) stopShell(id string) {
	stopped, err := m.cfg.Shells.Stop(id)
	if err != nil {
		m.commitUsage(m.sanitize(err.Error()))
		return
	}
	if stopped.AlreadyEnded {
		m.commitInfo([]span{{m.sanitize(id + " had already ended: " + stopped.End), m.th.muted}})
		return
	}
	m.commitDone([]span{{m.sanitize("stopped " + id), m.th.plain}})
}

func (m *model) commitShellResult(o agentdomain.Outcome, a permission.Action) {
	lead := span{"  " + glyphResult + " ", m.th.muted}
	if o.Status != agentdomain.StatusCompleted || o.IsError {
		m.commitResult(o)
		return
	}
	if m.cfg.Verbosity == VerbosityMinimal && a.Kind != permission.ActionShell && !a.Background {
		return
	}
	text := m.sanitize(o.Summary)
	if a.Kind == permission.ActionShell {
		text = a.Tool + " " + text
		if a.Shell.Operation == permission.ShellOutput {
			m.pollShell(a.Shell.ID, text)
			return
		}
	}
	m.commitWrapped(lead, text, m.th.success)
}

type shellPoll struct {
	id    string
	reads int
	text  string
}

func (p shellPoll) label() string {
	if p.reads == 1 {
		return p.text
	}
	return fmt.Sprintf("%s, read %d times", p.text, p.reads)
}

func (m *model) pollShell(id, text string) {
	reads := 1
	if m.poll != nil && m.poll.id == id {
		reads = m.poll.reads + 1
	} else {
		m.settlePoll()
	}
	m.poll = &shellPoll{id: id, reads: reads, text: text}
}

func (m *model) settlePoll() {
	if m.poll == nil {
		return
	}
	text := m.poll.label()
	m.poll = nil
	m.commitWrapped(span{"  " + glyphResult + " ", m.th.muted}, text, m.th.success)
}

func (m *model) pollLine() []string {
	if m.poll == nil {
		return nil
	}
	return gutter(span{"  " + glyphResult + " ", m.th.muted}, "    ", wrapLines(m.poll.label(), m.width-4), m.th.success)
}
