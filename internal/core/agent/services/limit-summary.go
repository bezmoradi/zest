package services

import (
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var summaryDiscards = map[conversation.StopKind]session.DiscardReason{
	conversation.StopOutputLimit:      session.DiscardOutputLimit,
	conversation.StopRefused:          session.DiscardRefused,
	conversation.StopContextLimit:     session.DiscardContextLimit,
	conversation.StopCompactionFailed: session.DiscardCompaction,
}

func (rn *run) summarize(end domain.RunEnd) domain.RunEnd {
	if !rn.cfg.SummarizeAtLimit || !domain.SummarizesAt(end) || rn.ctx.Err() != nil {
		return end
	}
	if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.LimitSummaryNotice(end.Limit)}); err != nil {
		return outputError(err)
	}
	if err := rn.record(session.Entry{Type: session.RecordLimitSummary, Text: domain.LimitSummaryText}); err != nil {
		return journalEnd(err)
	}
	rn.messages = append(rn.messages, conversation.UserMessage(domain.LimitSummaryText, nil))
	resp, failed, ok := rn.request(summaryRequest)
	if !ok {
		if failed.Reason == domain.EndCancelled {
			return failed
		}
		return rn.noSummary(end.Limit, "asking for it failed: "+failed.Message)
	}
	if resp.Stop.Kind != conversation.StopFinished || len(resp.Message.ToolCalls()) > 0 {
		reason, known := summaryDiscards[resp.Stop.Kind]
		if !known {
			reason = session.DiscardUnexpectedStop
		}
		if discarded := rn.discard(resp, reason, end); discarded.Reason != domain.EndLimit {
			return discarded
		}
		return rn.noSummary(end.Limit, fmt.Sprintf("the model's reply stopped with %q, so it was discarded and no tool ran", resp.Stop.Raw))
	}
	if kept, ok := rn.keep(resp); !ok {
		return kept
	}
	return rn.limitEnd(end.Limit)
}

func (rn *run) noSummary(limit domain.LimitKind, why string) domain.RunEnd {
	if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.NoSummaryNotice(why)}); err != nil {
		return outputError(err)
	}
	return rn.limitEnd(limit)
}
