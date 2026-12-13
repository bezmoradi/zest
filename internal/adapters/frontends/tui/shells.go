package tui

import (
	"fmt"
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	shellsNone  = "No background shells: Claude starts one with bash's background option, for a command that keeps running, such as a dev server."
	shellsAbout = "/shells stop <id> stops one; Zest stops them all when the session ends."
	bgNote      = "keeps running after this reply, until it ends, Claude stops it with shell_stop, you stop it with /shells stop, or the session ends"
)

type BackgroundShell struct {
	ID      string
	Command string
	Started time.Time
	Running bool
	End     string
}

type BackgroundShells interface {
	List() []BackgroundShell
	Stop(id string) (string, error)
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
		state := fmt.Sprintf("running%s%ds", separator, int(time.Since(s.Started)/time.Second))
		style := m.th.success
		if !s.Running {
			state, style = m.sanitize(s.End), m.th.muted
		}
		command, _, _ := strings.Cut(m.reveal(s.Command), "\n")
		rows = append(rows, reportRow{
			cols:  []span{{s.ID, m.th.accent}, {state, style}},
			value: []span{{command, m.th.plain}},
		})
	}
	m.commitReport(report{heading: "Background shells", groups: [][]reportRow{rows}, closing: shellsAbout})
}

func (m *model) stopShell(id string) {
	text, err := m.cfg.Shells.Stop(id)
	if err != nil {
		m.commitUsage(m.sanitize(err.Error()))
		return
	}
	m.commitInfo([]span{{m.sanitize(text), m.th.success}})
}

func (m *model) commitShellResult(o agentdomain.Outcome, a permission.Action) {
	lead := span{"  " + glyphResult + " ", m.th.muted}
	if o.Status != agentdomain.StatusCompleted || o.IsError {
		m.commitResult(o)
		return
	}
	text := m.sanitize(o.Summary)
	if a.Kind == permission.ActionShell {
		text = a.Tool + " " + text
	}
	m.commitWrapped(lead, text, m.th.success)
}
