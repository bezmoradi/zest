package services

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const steerLead = "The user sent this while you were working. It corrects or adds to the task; follow it from now on, ahead of anything earlier it contradicts:\n\n"

func (r *Runner) Steer(prompt domain.Prompt) bool {
	if strings.TrimSpace(prompt.Text) == "" {
		return false
	}
	prompt, _ = prompt.WithoutKeys(r.cfg.HiddenKeys())
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun == "" {
		return false
	}
	r.steers = append(r.steers, prompt)
	r.wakeWaiting()
	return true
}

func (r *Runner) wakeSteered() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wakeWaiting()
}

func (r *Runner) wakeWaiting() {
	if r.steerWake != nil {
		close(r.steerWake)
		r.steerWake = nil
	}
}

func (r *Runner) steered() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.steers) > 0 || r.handoff != nil && r.handoff.corrections.waiting() > 0 {
		pending := make(chan struct{})
		close(pending)
		return pending
	}
	if r.steerWake == nil {
		r.steerWake = make(chan struct{})
	}
	return r.steerWake
}

func (r *Runner) takeSteers() []domain.Prompt {
	r.mu.Lock()
	defer r.mu.Unlock()
	steers := r.steers
	r.steers = nil
	return steers
}

func (rn *run) applySteers() (domain.RunEnd, bool, bool) {
	end, ok, corrected := rn.applyCorrections()
	if !ok {
		return end, false, true
	}
	steers := rn.takeSteers()
	if len(steers) == 0 {
		return domain.RunEnd{}, true, corrected
	}
	for _, steer := range steers {
		text, sent, note := steer.Text, steerLead+steer.Text, rn.builderNote()
		if note != "" {
			sent = note + "\n\n" + sent
		}
		if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: sent, Typed: text, Note: note, ByUser: steer.ByUser, Images: steer.Images}); err != nil {
			return journalEnd(err), false, true
		}
		if err := rn.emit(domain.Event{Kind: domain.EventUserMessage, Text: text, Steer: true, Images: len(steer.Images)}); err != nil {
			return outputError(err), false, true
		}
		said := conversation.UserMessage(sent, steer.Images)
		said.ByUser, said.Note = steer.ByUser, note
		rn.say(said)
		rn.askedFor(steerLead+text, said)
		rn.addTyped(domain.WithImageCount(text, len(steer.Images)))
	}
	return domain.RunEnd{}, true, true
}
