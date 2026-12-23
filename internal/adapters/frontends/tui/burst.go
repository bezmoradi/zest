package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const burstGap = 20 * time.Millisecond

type waitingEnters struct {
	at  []time.Time
	gen int
}

type enterMsg struct{ gen int }

func (m *model) typing() bool {
	return m.approval == nil && m.panel == nil && m.detail == nil && !m.picking && m.leaving == leaveNone && !m.quitting
}

func (m *model) holdEnter() tea.Cmd {
	flushed := m.flushTyped()
	m.enters.at = append(m.enters.at, m.arrived)
	m.enters.gen++
	gen := m.enters.gen
	return tea.Batch(flushed, tea.Tick(burstGap, func(time.Time) tea.Msg { return enterMsg{gen: gen} }))
}

func (m *model) behindEnters(msg tea.Msg) (tea.Cmd, bool) {
	if len(m.enters.at) == 0 {
		return nil, false
	}
	switch msg := msg.(type) {
	case enterMsg:
		if msg.gen == m.enters.gen {
			return m.pressEnters(), true
		}
		return nil, true
	case tea.KeyPressMsg:
		if m.replaying && m.arrived.Sub(m.enters.at[len(m.enters.at)-1]) >= burstGap {
			break
		}
		if msg.Keystroke() == "enter" {
			return m.holdEnter(), true
		}
		if text, ok := burstText(msg); ok {
			breaks := len(m.enters.at)
			m.enters.at = nil
			if m.input.Value() == "" {
				return m.update(msg), true
			}
			m.insertTyped(strings.Repeat("\n", breaks))
			m.pasted = m.arrived
			if text != "" {
				return m.editInput(tea.PasteMsg{Content: text}), true
			}
			return nil, true
		}
	case tea.PasteMsg, approvalMsg, questionMsg, choiceMsg, leftoversMsg, sessionMsg, suspendMsg, contextDoneMsg:
	default:
		return nil, false
	}
	pressed := m.pressEnters()
	return tea.Batch(pressed, m.update(msg)), true
}

func burstText(k tea.KeyPressMsg) (string, bool) {
	switch k.Keystroke() {
	case "ctrl+j":
		return "", true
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
