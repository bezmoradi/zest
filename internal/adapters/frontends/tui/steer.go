package tui

import (
	"fmt"
	"slices"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	steeredNote    = "sent to the model mid-run"
	forThisTaskRow = "for this task: "
	queuedRow      = "queued: "

	maxWaitingRows = 5
)

func (m *model) steer(text, full string, att attached) bool {
	if m.session.Runner == nil || !m.steerable() || !m.session.Runner.Steer(agentdomain.Prompt{Text: full, ByUser: []string{full}, Images: att.images}) {
		return false
	}
	m.steering = append(m.steering, queuedPrompt{shown: text, text: full, att: att, pastes: m.pastedInto(text)})
	m.lastImage = max(m.lastImage, att.last)
	m.emptyInput()
	m.rememberPrompt(sentMessage(full, att))
	m.promptSent()
	m.clearHint()
	return true
}

func (m *model) steerable() bool {
	return m.run != nil && m.run.label == unlabeledRun
}

func (m *model) onSteered(text string) {
	var listed []string
	if i := slices.IndexFunc(m.steering, func(q queuedPrompt) bool { return q.text == text }); i >= 0 {
		text, listed = m.steering[i].shown, m.steering[i].att.listed
		m.steering = slices.Delete(m.steering, i, i+1)
		m.saveWaiting()
	}
	m.commitUser(text)
	m.commitAttached(listed)
	m.commitPromptNote(steeredNote)
}

func (m *model) unsteered() {
	m.queued = append(m.steering, m.queued...)
	m.steering = nil
}

func (m *model) messagesWait() bool {
	return len(m.steering)+len(m.queued) > 0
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
			lines = append(lines, m.waitingRow(forThisTaskRow, m.steering[i]))
			continue
		}
		lines = append(lines, m.waitingRow(queuedRow, m.queued[i-len(m.steering)]))
	}
	if shown < total {
		text := fmt.Sprintf("and %d more waiting", total-shown)
		if shown == 0 {
			text = agentdomain.CountOf(total, "message", "messages") + " waiting"
		}
		lines = append(lines, m.waitingRest(text))
	}
	return lines
}
