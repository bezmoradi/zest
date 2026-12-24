package tui

import (
	"fmt"
	"slices"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	steerKeysHint = "Enter steers · /queue queues"
	queueKeysHint = "Enter queues"
	steeredNote   = "sent to the model mid-run"

	maxWaitingRows = 5
)

func (m *model) steer(text, full string, att attached) bool {
	if m.session.Runner == nil || !m.steerable() || len(att.images) > 0 || !m.session.Runner.Steer(full) {
		return false
	}
	m.steering = append(m.steering, queuedPrompt{shown: text, text: full, att: att, pastes: m.pastedInto(text)})
	m.lastImage = max(m.lastImage, att.last)
	m.emptyInput()
	m.remember(full)
	m.promptSent()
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
		m.saveWaiting()
	}
	m.commitUser(text)
	m.commit(func() string {
		return strings.Join(barred("  ", wrapSpans([]span{{steeredNote, m.th.muted}}, m.width-2)), "\n")
	})
}

func (m *model) unsteered() {
	m.queued = append(m.steering, m.queued...)
	m.steering = nil
}

func (m *model) waitingLines(room int) []string {
	total := len(m.steering) + len(m.queued)
	if total == 0 {
		return nil
	}
	rows := min(max(room, 1), maxWaitingRows)
	shown := total
	if total > rows {
		shown = rows - 1
	}
	lines := make([]string, 0, rows)
	for i := range shown {
		if i < len(m.steering) {
			lines = append(lines, m.waitingRow("  steering: ", m.steering[i], m.width))
			continue
		}
		lines = append(lines, m.waitingRow("  queued: ", m.queued[i-len(m.steering)], m.width))
	}
	if shown < total {
		text := fmt.Sprintf("  and %d more waiting", total-shown)
		if shown == 0 {
			text = "  " + agentdomain.CountOf(total, "message", "messages") + " waiting"
		}
		lines = append(lines, m.th.muted.Render(fit(text, m.width)))
	}
	return lines
}
