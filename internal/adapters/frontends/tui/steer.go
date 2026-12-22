package tui

import (
	"slices"
	"strings"
)

const (
	runKeysHint = "Enter steers · /queue queues"
	steeredNote = "  sent to the model mid-run"
)

func (m *model) steer(text, full string, att attached) bool {
	if m.session.Runner == nil || len(att.images) > 0 || !m.session.Runner.Steer(full) {
		return false
	}
	m.steering = append(m.steering, queuedPrompt{shown: text, text: full, att: att})
	m.remember(strings.TrimSpace(text))
	m.input.Reset()
	m.pastes = nil
	m.clearHint()
	return true
}

func (m *model) onSteered(text string) {
	if i := slices.IndexFunc(m.steering, func(q queuedPrompt) bool { return q.text == text }); i >= 0 {
		text = m.steering[i].shown
		m.steering = slices.Delete(m.steering, i, i+1)
	}
	m.commitUser(text)
	m.commit(func() string { return m.th.muted.Render(fit(steeredNote, m.width)) })
}

func (m *model) unsteered() {
	m.queued = append(m.steering, m.queued...)
	m.steering = nil
}

func (m *model) steeringLines() []string {
	lines := make([]string, 0, len(m.steering))
	for _, q := range m.steering {
		lines = append(lines, m.waitingRow("  steering: ", q, m.width))
	}
	return lines
}
