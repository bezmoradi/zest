package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	leaveTitle       = "Leave read-only mode?"
	leaveMeans       = "The model can then run commands and edit files again, as your approval rules and autopilot allow."
	readOnlyUsage    = "usage: `/read-only [on|off]`"
	readOnlyCommands = "never run: read-only mode is on"
	readOnlyEdits    = "never applied: read-only mode is on"
	hooksOffWhile    = "no hook runs while it is on"
	readOnlyFixed    = "read-only mode can't be switched in this session"
)

func (m *model) readOnlyCommand(args []string) tea.Cmd {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		m.commitError(readOnlyUsage)
		return nil
	}
	if m.session.ReadOnly == nil {
		m.commitError(readOnlyFixed)
		return nil
	}
	if args[0] == "off" {
		if !m.readOnly {
			m.commitDone([]cell{{"read-only: off", asValue}})
			return nil
		}
		use := m.takeUse()
		return m.askLeave(func() tea.Cmd {
			m.counted(use, func() { m.switchReadOnly(false) })
			return nil
		})
	}
	m.switchReadOnly(true)
	return nil
}

type leaving struct {
	title   string
	means   string
	yes     string
	heldYes string
	heldNo  string
	stayed  string
	left    func() tea.Cmd
}

func (m *model) askLeave(left func() tea.Cmd) tea.Cmd {
	m.localPrompt++
	return m.openPrompt(&pendingApproval{kind: promptLeave, id: localPromptBase + m.localPrompt, leave: leaving{
		title:   leaveTitle,
		means:   leaveMeans,
		yes:     "leave",
		heldYes: "leaves read-only mode",
		heldNo:  "stays in read-only mode",
		stayed:  "read-only: still on",
		left:    left,
	}})
}

func (m *model) hooksOffNote() string {
	switch {
	case len(m.session.Hooks) == 0:
		return ""
	case m.hasGuards():
		return hooksOffWhile + ", so your before_tool guards are off too"
	}
	return hooksOffWhile
}

func (m *model) hooksOffTail() string {
	if note := m.hooksOffNote(); note != "" {
		return "; " + note
	}
	return ""
}

func (m *model) hasGuards() bool {
	return slices.ContainsFunc(m.session.Hooks, func(h agentdomain.Hook) bool { return h.Event == agentdomain.HookBeforeTool })
}

func (m *model) switchReadOnly(on bool) {
	if err := m.session.ReadOnly.SetReadOnly(m.parent, on); err != nil {
		m.commitError("couldn't switch read-only mode: " + m.errorText(err))
		return
	}
	m.readOnly = m.session.ReadOnly.ReadOnly()
	if !on {
		m.commitDone([]cell{{"read-only: off", asValue}})
		return
	}
	m.commitDone([]cell{{"read-only: on" + m.hooksOffTail() + m.runningShellsNote(), asValue}})
}

func (m *model) runningShellsNote() string {
	switch n := m.runningShells(); n {
	case 0:
		return ""
	case 1:
		return "; 1 background command is still running: the model can read its output but not stop it, and `/shells stop <id>` stops it"
	default:
		return fmt.Sprintf("; %d background commands are still running: the model can read their output but not stop them, and `/shells stop <id>` stops one", n)
	}
}

func (m *model) leaveInSettings() tea.Cmd {
	if err := m.chooseMode(settingReadOnly, "off"); err != nil {
		m.commitFailure(err, "")
	}
	return nil
}

func (m *model) answerLeave(leave bool) tea.Cmd {
	asked := m.approval.leave
	m.closeApproval()
	if !leave {
		m.commitNote(asked.stayed, asDetail)
		return nil
	}
	return asked.left()
}

func (m *model) carryReadOnly(previous bool) {
	if m.session.ReadOnly == nil {
		return
	}
	if m.session.ReadOnly.ReadOnly() != previous {
		if err := m.session.ReadOnly.SetReadOnly(m.parent, previous); err != nil {
			m.commitError("couldn't keep read-only mode for the new session: " + m.errorText(err))
		}
	}
	m.readOnly = m.session.ReadOnly.ReadOnly()
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
