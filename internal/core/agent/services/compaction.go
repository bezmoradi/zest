package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	mainConversation    = "the conversation"
	builderConversation = "the builder's conversation"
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
	ErrCallsPending     = conversation.OwnErrorf("a tool call is waiting for its result; `/compact` works once the run has ended")
	ErrBusy             = errors.New("a run is active")
)

func (rn *run) forBuilder() bool {
	return rn.currentHandoff() != nil
}

func (rn *run) conversation() string {
	if rn.forBuilder() {
		return builderConversation
	}
	return mainConversation
}

func (rn *run) ofBuilder() string {
	if rn.forBuilder() {
		return " of " + builderConversation
	}
	return ""
}

func automatically(refused bool) string {
	if refused {
		return " automatically after the API refused it as too long"
	}
	return " automatically"
}

func compactedNotice(conversation, how string) string {
	return conversation + " was compacted" + how + " to fit the context window: the model now sees a summary of the earlier turns, and the journal keeps the full record"
}

func (rn *run) autoCompactionFailedNotice() string {
	return "automatic compaction came back without a summary, so the API kept " + rn.conversation() + " as it was; the run goes on uncompacted"
}

const theCompaction = "; the compaction "

func (rn *run) contextLimitEnd(details ...string) domain.RunEnd {
	var msg strings.Builder
	msg.WriteString("the conversation no longer fits the model's context window")
	for _, detail := range details {
		if detail != "" {
			msg.WriteString("; " + detail)
		}
	}
	switch {
	case rn.justCompacted:
		msg.WriteString("; it was just compacted, which didn't help")
	case rn.failedCompaction != "":
		msg.WriteString(theCompaction + rn.failedCompaction)
	}
	return domain.RunEnd{Reason: domain.EndContextLimit, Message: msg.String() + rn.cfg.WaysOn.FullContext}
}

func (rn *run) onDemandFailedMessage(stop conversation.StopReason) string {
	return "the compaction came back without a summary" + noSummaryDetail(stop) + "; the conversation is unchanged. Carry on, or " + rn.cfg.WaysOn.NewSession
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
	end := domain.RunEnd{Reason: domain.EndError, Message: err.Error(), Own: conversation.OwnWords(err)}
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
	r.noLongerFits, r.justCompacted = false, false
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
		if r.resendBlocks && r.messages[len(r.messages)-1].Role != conversation.RoleUser {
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
		Tools:           rn.cfg.ToolsDeclared,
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

func (rn *run) requestCompaction(focus string, ends []int) (conversation.Response, int, error) {
	req := rn.compactionRequest()
	var resp conversation.Response
	var err error
	for i, last := 0, len(ends)-1; i <= last && (i == 0 || rn.ctx.Err() == nil); i = max(i+1, min(2*i, last)) {
		leftOut := len(rn.messages) - ends[i]
		if leftOut > 0 {
			rn.trace("compaction", "reason", "the whole conversation didn't fit the context window, so only the older messages are compacted", "left_out", leftOut)
		}
		req.Messages = rn.messages[:ends[i]]
		resp, err = rn.compactCall(req, focus)
		if !doesNotFit(err) {
			return resp, leftOut, err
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

func unreadFrom(messages []conversation.Message) int {
	for i, m := range slices.Backward(messages) {
		if m.Role != conversation.RoleAssistant {
			continue
		}
		if i == len(messages)-1 || len(m.ToolCalls()) > 0 {
			return i
		}
		return i + 1
	}
	return 0
}

func (rn *run) cutsBeforeUnread() []int {
	oldest := 1
	if rn.compacted {
		oldest = 2
	}
	var cuts []int
	for end := unreadFrom(rn.messages); end >= oldest; end-- {
		last := rn.messages[end-1]
		if last.Role != rn.messages[end].Role && len(last.ToolCalls()) == 0 {
			cuts = append(cuts, end)
		}
	}
	return cuts
}

func leftOutNotice(ofBuilder string, n int) string {
	if n == 1 {
		return "the compaction" + ofBuilder + " left out the newest message, which didn't fit the context window together with the rest: the model no longer sees it, and the journal keeps it"
	}
	return fmt.Sprintf("the compaction%s left out the newest %d messages, which didn't fit the context window together with the rest: the model no longer sees them, and the journal keeps them", ofBuilder, n)
}

func longerSummaryNotice(ofBuilder string, summary, replaced int64) string {
	return fmt.Sprintf("the summary%s is longer than what it replaced: about %s tokens instead of about %s, by Zest's estimate", ofBuilder, conversation.GroupDigits(summary), conversation.GroupDigits(replaced))
}

func (rn *run) summaryNotices(resp conversation.Response, leftOut int, stillSent bool) []string {
	var notices []string
	if leftOut > 0 && !stillSent {
		notices = append(notices, leftOutNotice(rn.ofBuilder(), leftOut))
	}
	summary, replaced := domain.EstimateTextTokens(resp.Summary), domain.EstimateTokens(rn.messages[:len(rn.messages)-leftOut])
	if summary > replaced {
		notices = append(notices, longerSummaryNotice(rn.ofBuilder(), summary, replaced))
	}
	return notices
}

func (rn *run) compact(focus string) domain.RunEnd {
	rn.compactAt = 0
	rn.trace("compaction", "reason", "asked for with `/compact`", "focus", focus)
	resp, leftOut, err := rn.requestCompaction(focus, append([]int{len(rn.messages)}, compactionCuts(rn.messages)...))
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
				msg += maybeToolChangeHint + rn.cfg.WaysOn.NewSession
			}
		}
		return domain.RunEnd{Reason: domain.EndError, Message: msg, Own: conversation.OwnWords(err)}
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
	notices := rn.summaryNotices(resp, leftOut, false)
	if err := rn.startFromSummary(resp, leftOut, false); err != nil {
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
	failure, end, ok := rn.compactByItself(append([]int{len(rn.messages)}, rn.cutsBeforeUnread()...), false)
	if !ok || failure == "" {
		return end, ok
	}
	return rn.autoCompactNotice("automatic compaction " + failure + "; " + rn.conversation() + " goes on uncompacted")
}

func (rn *run) compactRefused(refused domain.RunEnd) (domain.RunEnd, bool) {
	if refused.Reason != domain.EndContextLimit || rn.justCompacted || rn.failedCompaction != "" || rn.deps.Provider.CompactionTrigger(rn.cfg.Model) == 0 || rn.budget.BeforeRequest() != domain.LimitNone {
		return refused, false
	}
	cuts := rn.cutsBeforeUnread()
	if len(cuts) == 0 {
		return refused, false
	}
	failure, end, ok := rn.compactByItself(cuts, true)
	if !ok || failure == "" {
		return end, ok
	}
	refused.Message = strings.TrimSuffix(refused.Message, rn.cfg.WaysOn.FullContext) + theCompaction + failure + rn.cfg.WaysOn.FullContext
	return refused, false
}

func (rn *run) compactByItself(ends []int, refused bool) (failure string, end domain.RunEnd, ok bool) {
	rn.compactAt = 0
	resp, leftOut, err := rn.requestCompaction("", ends)
	if err != nil {
		end, ok := rn.compactionFailed(err)
		rn.failedCompaction = "failed: " + err.Error()
		return rn.failedCompaction, end, ok
	}
	if err := rn.countUsage(resp.Usage); err != nil {
		return "", outputError(err), false
	}
	if resp.Stop.Kind != conversation.StopCompacted {
		if err := rn.record(asCompaction(rn.discardedRecord(resp, session.DiscardCompaction))); err != nil {
			return "", journalEnd(err), false
		}
		rn.failedCompaction = "came back without a summary" + noSummaryDetail(resp.Stop)
		return rn.failedCompaction, domain.RunEnd{}, true
	}
	notices := rn.summaryNotices(resp, leftOut, true)
	if err := rn.startFromSummary(resp, leftOut, true); err != nil {
		return "", journalEnd(err), false
	}
	for _, notice := range append(notices, compactedNotice(rn.conversation(), automatically(refused))) {
		if end, ok := rn.autoCompactNotice(notice); !ok {
			return "", end, false
		}
	}
	return "", domain.RunEnd{}, true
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
	blocks := domain.Blocks(u.blocks, dated, u.text)
	if rn.resendBlocks {
		oldChat := rn.oldChatBlock(true)
		blocks = domain.Blocks(u.blocks, rn.notesBlock(true), oldChat, dated, u.text, rn.askedBlock(oldChat))
	}
	if blocks != "" {
		blocks = domain.HideKeysInProse(blocks, rn.cfg.HiddenKeys())
		if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: blocks, FromZest: true, Date: u.date, Mode: u.mode, Web: u.web, ToolChanges: u.tools, Guide: u.guide}); err != nil {
			return err
		}
		said := conversation.UserMessage(blocks, nil)
		said.From = conversation.SpeakerZest
		rn.appendSaved(u, said)
		rn.lastActivity = time.Time{}
	}
	rn.blocksSent()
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
		resp.Usage = perr.Usage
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

func (rn *run) startFromSummary(resp conversation.Response, leftOut int, stillSent bool) error {
	kept := asCompaction(keptRecord(resp))
	kept.Assistant.LeftOut, kept.Assistant.StillSent = leftOut, stillSent && leftOut > 0
	seq, err := rn.recordSeq(kept)
	if err != nil {
		return err
	}
	rn.startAt(resp.Message, leftOut, stillSent, seq)
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.contextUsed = 0
	return nil
}

func asCompaction(e session.Entry) session.Entry {
	e.Type = session.RecordCompaction
	return e
}
