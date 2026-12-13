package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	compactedNotice     = "the conversation was compacted to fit the context window: the model now sees a summary of the earlier turns, and the journal keeps the full record"
	autoCompactedNotice = "the conversation was compacted automatically to fit the context window: the model now sees a summary of the earlier turns, and the journal keeps the full record"
)

var (
	errNothingSent      = errors.New("nothing to retry: nothing has been sent yet")
	errAnswerArrived    = errors.New("nothing to retry: the last answer arrived in full")
	errRunStopped       = errors.New("nothing to retry: you stopped the last run")
	errRunFailed        = errors.New("nothing to retry: the last run ended with an error")
	errRunAtLimit       = errors.New("nothing to retry: the last run stopped at a limit")
	errJustCompacted    = errors.New("nothing to retry: the conversation was just compacted")
	errRunUnfinished    = errors.New("nothing to retry: the last run was interrupted before it ended")
	ErrNothingToCompact = errors.New("nothing to compact yet")
	ErrCallsPending     = errors.New("a tool call is waiting for its result; /compact works once the run has ended")
	ErrBusy             = errors.New("a run is active")
)

func contextLimitMessage(detail string) string {
	msg := "the conversation no longer fits the model's context window; no tool ran"
	if detail != "" {
		msg += "; " + detail
	}
	return msg + ". Summarize it with /compact in an interactive session, or start a new session (/new)"
}

func autoCompactionMessage(stop conversation.StopReason) string {
	msg := "automatic compaction failed: the summary came back empty"
	if stop.Detail != "" {
		msg += " (" + stop.Detail + ")"
	}
	return msg + ", so this conversation can't go on; no tool ran. Start a new session (/new)"
}

func onDemandFailedMessage(stop conversation.StopReason) string {
	return "the compaction came back without a summary" + noSummaryDetail(stop) + "; the conversation is unchanged. Carry on, or start a new session (/new)"
}

func autoOnDemandFailedMessage(stop conversation.StopReason) string {
	return "automatic compaction came back without a summary" + noSummaryDetail(stop) + "; the conversation goes on uncompacted"
}

func noSummaryDetail(stop conversation.StopReason) string {
	msg := ""
	if stop.Raw != "" {
		msg += fmt.Sprintf(" (stop reason %s", stop.Raw)
		if stop.Detail != "" {
			msg += ": " + stop.Detail
		}
		msg += ")"
	} else if stop.Detail != "" {
		msg += " (" + stop.Detail + ")"
	}
	return msg
}

func refusedEnd(err error) domain.RunEnd {
	end := domain.RunEnd{Reason: domain.EndError, Message: err.Error()}
	end.ExitCode = domain.ExitCodeFor(end)
	return end
}

func (r *Runner) setLastEnd(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastEnd = reason
}

func (r *Runner) CanRetry() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return ErrBusy
	}
	if domain.Retryable(r.lastEnd) && len(r.messages) > 0 && r.messages[len(r.messages)-1].Role == conversation.RoleUser {
		return nil
	}
	return r.nothingToRetry()
}

func (r *Runner) nothingToRetry() error {
	if len(r.messages) == 0 {
		return errNothingSent
	}
	switch r.lastEnd {
	case domain.EndCancelled.String():
		return errRunStopped
	case domain.EndError.String():
		return errRunFailed
	case domain.EndLimit.String():
		return errRunAtLimit
	case "":
		if r.resendBlocks {
			return errJustCompacted
		}
		return errRunUnfinished
	}
	return errAnswerArrived
}

func (r *Runner) CanCompact() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return ErrBusy
	}
	if len(r.messages) == 0 {
		return ErrNothingToCompact
	}
	if callsPending(r.messages) {
		return ErrCallsPending
	}
	return nil
}

func callsPending(messages []conversation.Message) bool {
	if len(messages) == 0 {
		return false
	}
	last := messages[len(messages)-1]
	return last.Role == conversation.RoleAssistant && len(last.ToolCalls()) > 0
}

func (r *Runner) Compact(ctx context.Context, focus string) domain.RunEnd {
	if err := r.CanCompact(); err != nil {
		return refusedEnd(err)
	}
	rn, err := r.newRun(ctx)
	if err != nil {
		return refusedEnd(err)
	}
	defer r.setActiveRun("")
	end := rn.compact(focus)
	end.ExitCode = domain.ExitCodeFor(end)
	return end
}

func (rn *run) compactionRequest() conversation.Request {
	return conversation.Request{
		Model:           rn.cfg.Model,
		System:          rn.cfg.System,
		Tools:           rn.tools,
		Messages:        append([]conversation.Message(nil), rn.messages...),
		MaxOutputTokens: rn.maxOutputTokens,
		Trace:           rn.scope(),
	}
}

func (rn *run) compact(focus string) domain.RunEnd {
	rn.compactDue = false
	rn.trace("compaction", "reason", "asked for with /compact", "focus", focus)
	resp, err := rn.deps.Provider.Compact(rn.ctx, rn.compactionRequest(), focus)
	if err != nil {
		var perr *conversation.ProviderError
		if errors.As(err, &perr) && perr.Usage != (conversation.Usage{}) {
			if err := rn.countUsage(perr.Usage); err != nil {
				return outputError(err)
			}
		}
		switch {
		case errors.Is(err, conversation.ErrUnsupported):
			return domain.RunEnd{Reason: domain.EndError, Message: "this provider can't compact a conversation; start a new session (/new)"}
		case rn.ctx.Err() != nil || errors.Is(err, context.Canceled) || (perr != nil && perr.Kind == conversation.ErrorCancelled):
			return cancelledEnd()
		}
		return domain.RunEnd{Reason: domain.EndError, Message: "the compaction request failed: " + err.Error() + "; the conversation is unchanged"}
	}
	if err := rn.countUsage(resp.Usage); err != nil {
		return outputError(err)
	}
	if resp.Stop.Kind != conversation.StopCompacted {
		if err := rn.record(compactionRecord(resp, session.DiscardCompaction)); err != nil {
			return journalEnd(err)
		}
		return domain.RunEnd{Reason: domain.EndCompactionFailed, Message: onDemandFailedMessage(resp.Stop)}
	}
	if err := rn.record(compactionRecord(resp, "")); err != nil {
		return journalEnd(err)
	}
	rn.mu.Lock()
	rn.contextFrom, rn.contextUsed = len(rn.messages), 0
	rn.messages = append(rn.messages, resp.Message)
	rn.lastEnd = ""
	rn.mu.Unlock()
	rn.resendBlocks = true
	return domain.RunEnd{Reason: domain.EndFinished}
}

func (rn *run) compactIfDue() (domain.RunEnd, bool) {
	if !rn.compactDue || rn.ctx.Err() != nil || callsPending(rn.messages) || rn.budget.BeforeRequest() != domain.LimitNone {
		return domain.RunEnd{}, true
	}
	rn.compactDue = false
	rn.trace("compaction", "reason", "the provider said the last reply left the context at or past its compaction trigger")
	resp, err := rn.deps.Provider.Compact(rn.ctx, rn.compactionRequest(), "")
	if err != nil {
		var perr *conversation.ProviderError
		isProvider := errors.As(err, &perr)
		if isProvider && perr.Usage != (conversation.Usage{}) {
			if err := rn.countUsage(perr.Usage); err != nil {
				return outputError(err), false
			}
		}
		if rn.ctx.Err() != nil || errors.Is(err, context.Canceled) || (isProvider && perr.Kind == conversation.ErrorCancelled) {
			return cancelledEnd(), false
		}
		return rn.autoCompactNotice("automatic compaction failed: " + err.Error() + "; the conversation goes on uncompacted")
	}
	if err := rn.countUsage(resp.Usage); err != nil {
		return outputError(err), false
	}
	if resp.Stop.Kind != conversation.StopCompacted {
		if err := rn.record(compactionRecord(resp, session.DiscardCompaction)); err != nil {
			return journalEnd(err), false
		}
		return rn.autoCompactNotice(autoOnDemandFailedMessage(resp.Stop))
	}
	if err := rn.record(compactionRecord(resp, "")); err != nil {
		return journalEnd(err), false
	}
	rn.mu.Lock()
	rn.contextFrom, rn.contextUsed = len(rn.messages), 0
	rn.messages = append(rn.messages, resp.Message)
	rn.mu.Unlock()
	rn.resendBlocks = true
	return rn.autoCompactNotice(autoCompactedNotice)
}

func (rn *run) sendBlocksIfDue() error {
	if !rn.resendBlocks || len(rn.messages) == 0 || rn.messages[len(rn.messages)-1].Role != conversation.RoleUser {
		return nil
	}
	if blocks := domain.Blocks(rn.cfg.Instructions, rn.cfg.Skills); blocks != "" {
		if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: blocks}); err != nil {
			return err
		}
		rn.messages = append(rn.messages, conversation.UserMessage(blocks, nil))
	}
	rn.resendBlocks = false
	return nil
}

func (rn *run) autoCompactNotice(text string) (domain.RunEnd, bool) {
	if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: text}); err != nil {
		return outputError(err), false
	}
	return domain.RunEnd{}, true
}

func compactionRecord(resp conversation.Response, reason session.DiscardReason) session.Entry {
	e := assistantRecord(resp, reason)
	e.Type = session.RecordCompaction
	return e
}
