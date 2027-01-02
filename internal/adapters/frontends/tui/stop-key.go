package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type stopKey int

const (
	stopsNothing stopKey = iota
	stopsAnswer
	stopWaits
	clearsText
	stopsBuilder
	quitsAtOnce
)

func (k stopKey) says() string {
	switch k {
	case stopsAnswer:
		return keysStopAnswer
	case stopWaits:
		return stoppingAnswer
	case clearsText:
		return keysClearText
	case stopsBuilder:
		return keysStopBuilder
	case quitsAtOnce:
		return keysQuitAtOnce
	case stopsNothing:
	}
	return ""
}

type stopState struct {
	does  stopKey
	since time.Time
}

func (m *model) stopDoes() stopKey {
	builder := m.builderWork()
	switch {
	case m.run != nil && !m.run.stopping:
		return stopsAnswer
	case m.run != nil && builder.AtWork() && time.Since(m.run.stopped) < shutdownGrace:
		return stopWaits
	case m.run != nil:
		return quitsAtOnce
	case !builder.AtWork():
		return stopsNothing
	case m.input.Value() != "":
		return clearsText
	case builder.Stopping:
		return quitsAtOnce
	}
	return stopsBuilder
}

func (m *model) noteStopKey() {
	if does := m.stopDoes(); does != m.stopKey.does {
		m.stopKey = stopState{does: does, since: time.Now()}
	}
}

func (m *model) interruptBesideBuilder() (tea.Cmd, bool) {
	if m.building == nil {
		return nil, false
	}
	if m.arrived.Sub(m.stopKey.since) < keyGuard {
		m.stopKey.since = later(m.stopKey.since, m.arrived)
		return nil, true
	}
	if !m.builderAtWork() {
		return nil, false
	}
	m.clearHint()
	switch m.stopDoes() {
	case stopsAnswer:
		m.stopRun()
	case clearsText:
		m.quitArm = time.Time{}
		cleared := m.clearDraft()
		if m.approval != nil {
			m.dropBlankText()
		}
		return cleared, true
	case stopsBuilder:
		m.stopBuilder()
	case quitsAtOnce:
		m.cfg.Kill()
		if m.run != nil {
			m.run.cancel()
			m.commitInterrupted()
			m.commitEnd(agentdomain.RunEnd{Reason: agentdomain.EndCancelled})
		}
		return m.quit(agentdomain.ExitInterrupted), true
	case stopWaits, stopsNothing:
	}
	return nil, true
}
