package services

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const steerLead = "The user sent this while you were working. It corrects or adds to the task; follow it from now on, ahead of anything earlier it contradicts:\n\n"

func (r *Runner) Steer(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	text = domain.HideKeysInProse(text, r.cfg.HiddenKeys())
	return r.steerBuilder(text) || r.queueSteer(text)
}

func (r *Runner) queueSteer(text string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun == "" && !r.awaitsRun {
		return false
	}
	r.steers = append(r.steers, text)
	if r.steerWake != nil {
		close(r.steerWake)
		r.steerWake = nil
	}
	return true
}

func (r *Runner) steered() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.steers) > 0 {
		pending := make(chan struct{})
		close(pending)
		return pending
	}
	if r.steerWake == nil {
		r.steerWake = make(chan struct{})
	}
	return r.steerWake
}

func (r *Runner) takeSteers() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	steers := r.steers
	r.steers = nil
	return steers
}

func (rn *run) applySteers() (domain.RunEnd, bool, bool) {
	steers := rn.takeSteers()
	if len(steers) == 0 {
		return domain.RunEnd{}, true, false
	}
	for _, text := range steers {
		sent := steerLead + text
		if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: sent, Typed: text}); err != nil {
			return journalEnd(err), false, true
		}
		if err := rn.emit(domain.Event{Kind: domain.EventUserMessage, Text: text, Steer: true}); err != nil {
			return outputError(err), false, true
		}
		rn.messages = append(rn.messages, conversation.UserMessage(sent, nil))
		rn.addTyped(domain.ReviewPromptLine(text, 0))
	}
	return domain.RunEnd{}, true, true
}
