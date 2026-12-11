package services

import (
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

func (rn *run) outputLimit(resp conversation.Response) (domain.RunEnd, bool) {
	limitEnd := domain.RunEnd{Reason: domain.EndOutputLimit, Message: "output limit reached; no tool ran"}
	if end := rn.discard(resp, session.DiscardOutputLimit, limitEnd); end.Reason != domain.EndOutputLimit {
		return end, false
	}
	if !rn.cfg.ContinueOutputLimit || rn.continued == domain.MaxOutputLimitContinues {
		return limitEnd, false
	}
	if kind := rn.budget.BeforeRequest(); kind != domain.LimitNone {
		return rn.limitEnd(kind), false
	}
	if err := rn.record(session.Entry{Type: session.RecordOutputLimitContinue, Text: domain.OutputLimitContinueText}); err != nil {
		return journalEnd(err), false
	}
	rn.messages = append(rn.messages, conversation.UserMessage(domain.OutputLimitContinueText, nil))
	rn.continued++
	if err := rn.emit(domain.Event{Kind: domain.EventOutputLimitContinue, Continue: domain.OutputLimitContinue{Try: rn.continued}}); err != nil {
		return outputError(err), false
	}
	return domain.RunEnd{}, true
}
