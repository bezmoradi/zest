package services

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var errNothingToWake = errors.New("no watched background shell has news")

func (r *Runner) Wake(ctx context.Context) domain.RunEnd {
	if r.deps.Watch == nil || !r.deps.Watch.Pending() {
		return refusedEnd(errNothingToWake)
	}
	rn, err := r.newRun(ctx)
	if err != nil {
		return refusedEnd(err)
	}
	rn.budget = r.lastMessageBudget()
	rn.noChannel = r.denials
	notices := r.deps.Watch.Take()
	if len(notices) == 0 {
		r.setActiveRun("")
		return refusedEnd(errNothingToWake)
	}
	return r.runClaimed(rn, func(rn *run) domain.RunEnd {
		if end, ok := rn.deliver(notices); !ok {
			return end
		}
		return rn.turns()
	})
}

func (r *Runner) WakeRefusal() string {
	return r.lastMessageBudget().WakeRefusal()
}

func (rn *run) expectsNews() bool {
	return rn.deps.Watch != nil && (rn.deps.Watch.Watching() || rn.deps.Watch.Pending())
}

func (rn *run) deliverShellNotices() (domain.RunEnd, bool) {
	if rn.deps.Watch == nil || len(rn.messages) == 0 || rn.messages[len(rn.messages)-1].Role != conversation.RoleUser {
		return domain.RunEnd{}, true
	}
	notices := rn.deps.Watch.Take()
	if len(notices) == 0 {
		return domain.RunEnd{}, true
	}
	return rn.deliver(notices)
}

func (rn *run) deliver(notices []string) (domain.RunEnd, bool) {
	rn.worked.Store(true)
	block := session.NoticeBlock(notices)
	if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: block}); err != nil {
		return journalEnd(err), false
	}
	rn.messages = append(rn.messages, conversation.UserMessage(block, nil))
	for _, text := range notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: text}); err != nil {
			return outputError(err), false
		}
	}
	return domain.RunEnd{}, true
}
