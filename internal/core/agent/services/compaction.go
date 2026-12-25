package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	compactedNotice            = "the conversation was compacted to fit the context window: the model now sees a summary of the earlier turns, and the journal keeps the full record"
	autoCompactedNotice        = "the conversation was compacted automatically to fit the context window: the model now sees a summary of the earlier turns, and the journal keeps the full record"
	autoCompactionFailedNotice = "automatic compaction came back without a summary, so the API kept the conversation as it was; the run goes on uncompacted"
)

var (
	errNothingSent      = errors.New("nothing to retry: nothing has been sent yet")
	errAnswerArrived    = errors.New("nothing to retry: the last answer arrived in full")
	errRunStopped       = errors.New("nothing to retry: you stopped the last run")
	errRunFailed        = errors.New("nothing to retry: the last run ended with an error")
	errRunAtLimit       = errors.New("nothing to retry: the last run stopped at a limit")
	errJustCompacted    = errors.New("nothing to retry: the conversation was just compacted")
	errRunUnfinished    = errors.New("nothing to retry: the last run was interrupted before it ended")
	errCompactedAlready = errors.New("nothing to compact yet: nothing was said since the last compaction")
	ErrNothingToCompact = errors.New("nothing to compact yet")
	ErrCallsPending     = errors.New("a tool call is waiting for its result; /compact works once the run has ended")
	ErrBusy             = errors.New("a run is active")
)

func (rn *run) contextLimitMessage(detail string) string {
	msg := "the conversation no longer fits the model's context window; no tool ran"
	if detail != "" {
		msg += "; " + detail
	}
	return msg + rn.cfg.WaysOn.FullContext
}

func (rn *run) onDemandFailedMessage(stop conversation.StopReason) string {
	return "the compaction came back without a summary" + noSummaryDetail(stop) + "; the conversation is unchanged. Carry on, or " + rn.cfg.WaysOn.NewSession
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

func (r *Runner) setLastEnd(end domain.RunEnd) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastEnd = end.Reason.String()
	r.lastResendable = end.Resendable
	if end.Reason == domain.EndContextLimit {
		r.noLongerFits = true
	}
}

func (r *Runner) answerFits() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noLongerFits = false
}

func (r *Runner) CanRetry() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return ErrBusy
	}
	if (r.lastResendable || domain.Retryable(r.lastEnd)) && len(r.messages) > 0 && r.messages[len(r.messages)-1].Role == conversation.RoleUser {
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
	case domain.EndContextLimit.String():
		return errors.New("nothing to retry: the conversation no longer fits the model's context window, so sending it again would fail the same way" + r.cfg.WaysOn.FullContext)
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
	if r.resendBlocks && len(r.messages) == 1 && r.messages[0].Text() == "" {
		return errCompactedAlready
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
	defer r.endActiveRun()
	end := rn.compact(domain.HideKeysInProse(focus, r.cfg.HiddenKeys()))
	end.ExitCode = domain.ExitCodeFor(end)
	return end
}

func (rn *run) compactionRequest() conversation.Request {
	return conversation.Request{
		Model:           rn.cfg.Model,
		System:          rn.cfg.System,
		Tools:           rn.tools,
		Messages:        rn.messages,
		MaxOutputTokens: rn.maxOutputTokens,
		Web:             rn.cfg.WebDeclared,
		Brief:           rn.cfg.Brief,
		Effort:          rn.effortLevels(),
		Measured:        rn.measured,
		Trace:           rn.scope(),
		OnWait:          rn.emitWait,
	}
}

func (rn *run) requestCompaction(focus string) (conversation.Response, int, error) {
	req := rn.compactionRequest()
	resp, err := rn.compactCall(req, focus)
	if !doesNotFit(err) {
		return resp, 0, err
	}
	cuts := compactionCuts(rn.messages)
	for i := 1; i <= len(cuts) && rn.ctx.Err() == nil; i *= 2 {
		end := cuts[i-1]
		rn.trace("compaction", "reason", "the whole conversation didn't fit the context window, so only the older messages are compacted", "left_out", len(rn.messages)-end)
		req.Messages = rn.messages[:end]
		resp, err = rn.compactCall(req, focus)
		if !doesNotFit(err) {
			return resp, len(rn.messages) - end, err
		}
	}
	return resp, 0, err
}

func (rn *run) compactCall(req conversation.Request, focus string) (conversation.Response, error) {
	send := func() (conversation.Response, error) {
		req.DropThinking = rn.dropThinking
		return rn.callModel("compaction", req, func() (conversation.Response, error) { return rn.deps.Provider.Compact(rn.ctx, req, focus) })
	}
	resp, err := send()
	dropped, ended := rn.dropRefusedThinking(err)
	if ended != nil {
		return conversation.Response{}, ended
	}
	if !dropped {
		return resp, err
	}
	return send()
}

func doesNotFit(err error) bool {
	var perr *conversation.ProviderError
	return errors.As(err, &perr) && perr.DoesNotFit()
}

func compactionCuts(messages []conversation.Message) []int {
	var cuts []int
	for end := len(messages) - 1; end > 0; end-- {
		if last := messages[end-1]; last.Role == conversation.RoleUser || len(last.ToolCalls()) == 0 {
			cuts = append(cuts, end)
		}
	}
	return cuts
}

func leftOutNotice(n int) string {
	if n == 1 {
		return "the compaction left out the newest message, which didn't fit the context window together with the rest: the model no longer sees it, and the journal keeps it"
	}
	return fmt.Sprintf("the compaction left out the newest %d messages, which didn't fit the context window together with the rest: the model no longer sees them, and the journal keeps them", n)
}

func longerSummaryNotice(summary, replaced int64) string {
	return fmt.Sprintf("the summary is longer than what it replaced: about %s tokens instead of about %s, by Zest's estimate", conversation.GroupDigits(summary), conversation.GroupDigits(replaced))
}

func (rn *run) summaryNotices(resp conversation.Response, leftOut int) []string {
	var notices []string
	if leftOut > 0 {
		notices = append(notices, leftOutNotice(leftOut))
	}
	summary, replaced := domain.EstimateTextTokens(resp.Summary), domain.EstimateTokens(rn.messages[:len(rn.messages)-leftOut])
	if summary > replaced {
		notices = append(notices, longerSummaryNotice(summary, replaced))
	}
	return notices
}

func (rn *run) compact(focus string) domain.RunEnd {
	rn.compactAt = 0
	rn.trace("compaction", "reason", "asked for with /compact", "focus", focus)
	resp, leftOut, err := rn.requestCompaction(focus)
	if err != nil {
		if errors.Is(err, conversation.ErrUnsupported) {
			return domain.RunEnd{Reason: domain.EndError, Message: "this provider can't compact a conversation; " + rn.cfg.WaysOn.NewSession}
		}
		if end, ok := rn.compactionFailed(err); !ok {
			return end
		}
		msg := "the compaction request failed: " + err.Error() + "; the conversation is unchanged"
		if perr, ok := errors.AsType[*conversation.ProviderError](err); ok {
			msg += rn.refusalHint(perr)
			if maybeToolChange(perr) {
				msg += rn.toolSwitchHint(perr, maybeToolChangeHint, orWebBackOnIfOff)
			}
		}
		return domain.RunEnd{Reason: domain.EndError, Message: msg}
	}
	if err := rn.countUsage(resp.Usage); err != nil {
		return outputError(err)
	}
	if resp.Stop.Kind != conversation.StopCompacted {
		if err := rn.record(asCompaction(rn.discardedRecord(resp, session.DiscardCompaction))); err != nil {
			return journalEnd(err)
		}
		return domain.RunEnd{Reason: domain.EndCompactionFailed, Message: rn.onDemandFailedMessage(resp.Stop)}
	}
	notices := rn.summaryNotices(resp, leftOut)
	if err := rn.startFromSummary(resp, leftOut); err != nil {
		return journalEnd(err)
	}
	rn.mu.Lock()
	rn.lastEnd, rn.lastResendable, rn.noLongerFits = "", false, false
	rn.mu.Unlock()
	for _, notice := range notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return outputError(err)
		}
	}
	return domain.RunEnd{Reason: domain.EndFinished}
}

func (rn *run) compactIfDue() (domain.RunEnd, bool) {
	if rn.compactAt == 0 || rn.ctx.Err() != nil || callsPending(rn.messages) || rn.budget.BeforeRequest() != domain.LimitNone {
		return domain.RunEnd{}, true
	}
	estimate, imageBytes := rn.nextRequestSize()
	if estimate < rn.compactAt && imageBytes < domain.CompactAtImageBytes {
		return domain.RunEnd{}, true
	}
	rn.trace("compaction", "reason", "the next request would reach the size at which the provider needs Zest to compact", "estimated_tokens", estimate, "trigger_tokens", rn.compactAt, "image_bytes", imageBytes)
	rn.compactAt = 0
	resp, leftOut, err := rn.requestCompaction("")
	if err != nil {
		if end, ok := rn.compactionFailed(err); !ok {
			return end, false
		}
		return rn.autoCompactNotice("automatic compaction failed: " + err.Error() + "; the conversation goes on uncompacted")
	}
	if err := rn.countUsage(resp.Usage); err != nil {
		return outputError(err), false
	}
	if resp.Stop.Kind != conversation.StopCompacted {
		if err := rn.record(asCompaction(rn.discardedRecord(resp, session.DiscardCompaction))); err != nil {
			return journalEnd(err), false
		}
		return rn.autoCompactNotice(autoOnDemandFailedMessage(resp.Stop))
	}
	notices := rn.summaryNotices(resp, leftOut)
	if err := rn.startFromSummary(resp, leftOut); err != nil {
		return journalEnd(err), false
	}
	for _, notice := range notices {
		if end, ok := rn.autoCompactNotice(notice); !ok {
			return end, false
		}
	}
	return rn.autoCompactNotice(autoCompactedNotice)
}

func (rn *run) sendBlocksIfDue() error {
	if len(rn.messages) == 0 {
		return nil
	}
	justCompacted := rn.compacted && len(rn.messages) == 1
	if !justCompacted && rn.messages[len(rn.messages)-1].Role != conversation.RoleUser {
		return nil
	}
	now := time.Now()
	u := rn.dueUpdate(now)
	if u.web != conversation.WebTurnedOff && rn.awaitsServerTool() {
		return nil
	}
	dated := rn.datedNote(u, now)
	blocks := domain.Blocks(dated, u.text)
	if rn.resendBlocks {
		blocks = domain.Blocks(rn.instructionsText(), rn.cfg.Skills, rn.notesBlock(true), dated, u.text, session.RequestBlock(rn.asked))
	}
	if blocks != "" {
		blocks = domain.HideKeysInProse(blocks, rn.cfg.HiddenKeys())
		if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: blocks, FromZest: true, Date: u.date, Mode: u.mode, Web: u.web}); err != nil {
			return err
		}
		rn.appendSaved(u, blocks, nil)
		rn.lastActivity = time.Time{}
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

func (rn *run) compactionFailed(err error) (domain.RunEnd, bool) {
	if ended, ok := errors.AsType[*endedError](err); ok {
		return ended.end, false
	}
	var perr *conversation.ProviderError
	isProvider := errors.As(err, &perr)
	if rn.ctx.Err() != nil || errors.Is(err, context.Canceled) || (isProvider && perr.Kind == conversation.ErrorCancelled) {
		if isProvider && perr.Usage != (conversation.Usage{}) {
			if end, ok := rn.countUnjournaled(perr.Usage); !ok {
				return end, false
			}
		}
		return domain.CancelledEnd(), false
	}
	resp := conversation.Response{Stop: conversation.StopReason{Kind: conversation.StopCompactionFailed, Detail: err.Error()}}
	if isProvider {
		resp.Usage, resp.RequestID = perr.Usage, perr.RequestID
	}
	if err := rn.record(asCompaction(rn.discardedRecord(resp, session.DiscardCompaction))); err != nil {
		return journalEnd(err), false
	}
	if resp.Usage != (conversation.Usage{}) {
		if err := rn.countUsage(resp.Usage); err != nil {
			return outputError(err), false
		}
	}
	return domain.RunEnd{}, true
}

func (rn *run) startFromSummary(resp conversation.Response, leftOut int) error {
	kept := asCompaction(keptRecord(resp))
	kept.Assistant.LeftOut = leftOut
	if err := rn.record(kept); err != nil {
		return err
	}
	rn.startAt(resp.Message, leftOut)
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.contextUsed = 0
	return nil
}

func asCompaction(e session.Entry) session.Entry {
	e.Type = session.RecordCompaction
	return e
}
