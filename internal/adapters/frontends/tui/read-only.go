package tui

import (
	"fmt"
	"strings"
)

const (
	readOnlyText     = "read-only"
	leaveReadOnly    = "Leave read-only mode? The model can then run commands and edit files again, as your approval rules and autopilot allow. y leave · n or Esc stay"
	readOnlyUsage    = "usage: /read-only [on|off]"
	readOnlyCommands = "never run: read-only mode is on, so the model can only read, search and explore"
	readOnlyEdits    = "never applied: read-only mode is on"
	readOnlyFixed    = "read-only mode can't be switched in this session"
)

type leaveAsk int

const (
	leaveNone leaveAsk = iota
	leaveCommand
	leaveSettings
)

func (m *model) readOnlyCommand(args []string) {
	if len(args) == 0 {
		m.openPicker(settingReadOnly)
		return
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		m.commitUsage(readOnlyUsage)
		return
	}
	if m.session.ReadOnly == nil {
		m.commitError(readOnlyFixed)
		return
	}
	if args[0] == "off" {
		if !m.readOnly {
			m.commitDone([]span{{"read-only: off", m.th.plain}})
			return
		}
		m.leaving = leaveCommand
		return
	}
	m.switchReadOnly(true)
}

func (m *model) hooksOffNote() string {
	if len(m.session.Hooks) == 0 {
		return ""
	}
	return "; no hook runs while it is on, so your before_tool guards are off too"
}

func (m *model) switchReadOnly(on bool) {
	if err := m.session.ReadOnly.SetReadOnly(m.parent, on); err != nil {
		m.commitError("couldn't switch read-only mode: " + m.sanitize(err.Error()))
		return
	}
	m.readOnly = m.session.ReadOnly.ReadOnly()
	if !on {
		m.commitDone([]span{{"read-only: off", m.th.plain}})
		return
	}
	m.commitDone([]span{{"read-only: on" + m.hooksOffNote() + m.runningShellsNote(), m.th.plain}})
}

func (m *model) runningShellsNote() string {
	switch n := m.runningShells(); n {
	case 0:
		return ""
	case 1:
		return "; 1 background command is still running: the model can read its output but not stop it, and /shells stop <id> stops it"
	default:
		return fmt.Sprintf("; %d background commands are still running: the model can read their output but not stop them, and /shells stop <id> stops one", n)
	}
}

func (m *model) leavingKey(stroke string) {
	switch stroke {
	case "y":
		from := m.leaving
		m.leaving = leaveNone
		if from != leaveSettings {
			m.switchReadOnly(false)
			return
		}
		if err := m.chooseMode(settingReadOnly, "off"); err != nil {
			m.commitFailure(err, "")
		}
	case "n", "esc", "ctrl+c":
		m.leaving = leaveNone
		m.commitInfo([]span{{"read-only: still on", m.th.muted}})
	}
}

func (m *model) leavingLines() []string {
	if m.leaving == leaveNone {
		return nil
	}
	lead := glyphNotice + " "
	indent := strings.Repeat(" ", len([]rune(lead)))
	lines := wrapLines(leaveReadOnly, m.width-len([]rune(lead)))
	return gutter(span{lead, m.th.warning.Bold(true)}, indent, lines, m.th.warning)
}

func (m *model) carryReadOnly(previous bool) {
	if m.session.ReadOnly == nil {
		return
	}
	if m.session.ReadOnly.ReadOnly() != previous {
		if err := m.session.ReadOnly.SetReadOnly(m.parent, previous); err != nil {
			m.commitError("couldn't keep read-only mode for the new session: " + m.sanitize(err.Error()))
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
