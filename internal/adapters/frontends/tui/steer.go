package tui

import (
	"slices"
	"strings"
)

const (
	steerKeysHint = "Enter steers · /queue queues"
	queueKeysHint = "Enter queues"
	steeredNote   = "  sent to the model mid-run"
)

func (m *model) steer(text, full string, att attached) bool {
	if m.session.Runner == nil || !m.steerable() || len(att.images) > 0 || !m.session.Runner.Steer(full) {
		return false
	}
	m.steering = append(m.steering, queuedPrompt{shown: text, text: full, att: att})
	m.remember(strings.TrimSpace(text))
	m.input.Reset()
	m.pastes = nil
	m.clearHint()
	return true
}

func (m *model) steerable() bool {
	return m.run != nil && m.run.label == unlabeledRun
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
		first, _, _ := strings.Cut(m.prose(q.shown), "\n")
		lines = append(lines, fit(spans(span{"  steering: ", m.th.muted}, span{first, m.th.plain}), m.width))
	}
	return lines
}
