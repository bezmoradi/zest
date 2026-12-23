package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const burstGap = 20 * time.Millisecond

type waitingEnters struct {
	at      []time.Time
	ticking bool
}

type enterMsg struct{}

type typedBurst struct {
	on bool
	at time.Time
}

func (m *model) typing() bool {
	return m.approval == nil && m.panel == nil && m.detail == nil && !m.picking && m.leaving == leaveNone && !m.quitting
}

func (m *model) holdEnter() tea.Cmd {
	m.enters.at = append(m.enters.at, m.arrived)
	if m.enters.ticking {
		return nil
	}
	return m.pressLater()
}

func (m *model) pressLater() tea.Cmd {
	m.enters.ticking = true
	return tea.Tick(burstGap, func(time.Time) tea.Msg { return enterMsg{} })
}

func (m *model) onEnterTick() tea.Cmd {
	m.enters.ticking = false
	if len(m.enters.at) == 0 {
		return nil
	}
	end := m.enters.at[len(m.enters.at)-1].Add(burstGap)
	if m.keysComeBefore(end) {
		return m.pressLater()
	}
	return m.pressEnters()
}

func (m *model) onTypedTick() tea.Cmd {
	if m.burst.on && m.keysComeBefore(m.burst.at.Add(burstGap)) {
		return flushLater()
	}
	return m.flushTyped()
}

func (m *model) keysComeBefore(end time.Time) bool {
	return m.arrived.Before(end) || m.typedInput != nil && m.typedInput.waitsBefore(end)
}

func (m *model) behindEnters(msg tea.Msg) (tea.Cmd, bool) {
	if len(m.enters.at) == 0 {
		return nil, false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.arrived.Sub(m.enters.at[len(m.enters.at)-1]) >= burstGap {
			break
		}
		if msg.Keystroke() == "enter" {
			return m.holdEnter(), true
		}
		if text, ok := burstText(msg); ok {
			breaks := strings.Repeat("\n", len(m.enters.at))
			if msg.Keystroke() == "ctrl+j" {
				text = ""
			}
			if m.input.Value() == "" && len(m.typed) == 0 {
				breaks = ""
			}
			m.enters.at = nil
			return m.typeBurst(breaks + text), true
		}
	case tea.PasteMsg, approvalMsg, questionMsg, choiceMsg, leftoversMsg, sessionMsg, suspendMsg, contextDoneMsg:
	default:
		return nil, false
	}
	pressed := m.pressEnters()
	return tea.Batch(pressed, m.update(msg)), true
}

func (m *model) inBurst() bool {
	return m.burst.on && m.arrived.Sub(m.burst.at) < burstGap
}

func (m *model) typeBurst(text string) tea.Cmd {
	m.burst = typedBurst{on: true, at: m.arrived}
	m.pasted = m.arrived
	if text == "" {
		return nil
	}
	return m.bufferTyped(text)
}

func burstText(k tea.KeyPressMsg) (string, bool) {
	switch k.Keystroke() {
	case "ctrl+j":
		return "\n", true
	case "tab":
		return "\t", true
	}
	return k.Text, k.Text != "" && k.Mod&^tea.ModShift == 0
}

func (m *model) pressEnters() tea.Cmd {
	waiting, now := m.enters.at, m.arrived
	m.enters.at = nil
	var cmds []tea.Cmd
	for _, at := range waiting {
		m.arrived = at
		enter := tea.KeyPressMsg{Code: tea.KeyEnter}
		cmd, held := m.hold(enter)
		if !held {
			cmd = m.onKey(enter)
		}
		cmds = append(cmds, cmd)
	}
	m.arrived = now
	return tea.Batch(cmds...)
}
