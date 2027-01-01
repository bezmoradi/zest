package services

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var hookStatuses = map[domain.HookStatus]string{
	domain.HookPassed:     session.HookStatusPassed,
	domain.HookFailed:     session.HookStatusFailed,
	domain.HookTimedOut:   session.HookStatusTimedOut,
	domain.HookNotStarted: session.HookStatusNotStarted,
	domain.HookKilled:     session.HookStatusKilled,
	domain.HookCancelled:  session.HookStatusCancelled,
	domain.HookAsked:      session.HookStatusAsked,
}

func (rn *run) hookInput(event domain.HookEvent) domain.HookInput {
	return domain.HookInput{Event: event, SessionID: rn.cfg.SessionID, SessionRoot: rn.cfg.SessionRoot}
}

func (rn *run) hooksFor(in domain.HookInput) []domain.Hook {
	if rn.readOnlyRun {
		return nil
	}
	var hooks []domain.Hook
	for _, hook := range rn.cfg.Hooks {
		if hook.RunsFor(in) {
			hooks = append(hooks, hook)
		}
	}
	return hooks
}

type hookVerdict struct {
	failed []domain.HookRun
	asked  []domain.HookRun
}

func (rn *run) runHooks(in domain.HookInput, failClosed bool, message func([]domain.HookRun) string) (hookVerdict, *halt) {
	hooks := rn.hooksFor(in)
	var all hookVerdict
	for i := 0; i < len(hooks); {
		next := i + 1
		for hooks[i].Parallel && next < len(hooks) && hooks[next].Parallel {
			next++
		}
		group, h := rn.runHookGroup(in, hooks[i:next], failClosed, message)
		if h != nil || len(group.failed) > 0 {
			return hookVerdict{failed: group.failed}, h
		}
		all.asked = append(all.asked, group.asked...)
		i = next
	}
	return all, nil
}

type hookResult struct {
	run     domain.HookRun
	err     error
	elapsed time.Duration
}

func (rn *run) runHookGroup(in domain.HookInput, group []domain.Hook, failClosed bool, message func([]domain.HookRun) string) (hookVerdict, *halt) {
	if rn.ctx.Err() != nil {
		return hookVerdict{}, &halt{end: domain.CancelledEnd(), rest: domain.NotRunCancelled}
	}
	if rn.deps.Hooks == nil {
		end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("can't run %s: no hook runner is set up", group[0])}
		return hookVerdict{}, &halt{end: end, rest: domain.NotRunInterrupted}
	}
	if in.Event == domain.HookTurnEnd && rn.snapshotsOn() {
		notice, err := rn.startTask()
		if err != nil {
			return hookVerdict{}, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
		if notice != "" {
			if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice, Own: undoHints}); err != nil {
				return hookVerdict{}, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
			}
		}
		if rn.task == nil {
			return hookVerdict{}, &halt{end: domain.CancelledEnd(), rest: domain.NotRunCancelled}
		}
		if !rn.task.changing {
			rn.task.checked = rn.task.after
		}
		if err := rn.recordTaskBefore(true); err != nil {
			return hookVerdict{}, &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
	}
	for _, hook := range group {
		start := session.Entry{Type: session.RecordHookStarted, CallID: in.CallID, Hook: session.HookRecord{Event: string(hook.Event), Command: slices.Clone(hook.Command)}}
		if err := rn.recordSync(start); err != nil {
			return hookVerdict{}, &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
		if err := rn.emit(domain.Event{Kind: domain.EventHookStarted, CallID: in.CallID, Hook: domain.HookRun{Hook: hook, CallID: in.CallID}}); err != nil {
			return hookVerdict{}, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	results := make([]hookResult, len(group))
	var wg sync.WaitGroup
	for i, hook := range group {
		wg.Go(func() {
			started := time.Now()
			res, err := rn.deps.Hooks.Run(rn.ctx, hook, in)
			res.Hook, res.CallID = hook, in.CallID
			results[i] = hookResult{run: res.Judged(), err: err, elapsed: time.Since(started)}
		})
	}
	wg.Wait()
	var verdict hookVerdict
	cancelled := false
	for _, r := range results {
		rn.trace("hook", "call_id", in.CallID, "event", string(r.run.Hook.Event), "command", r.run.Hook.Command, "status", hookStatuses[r.run.Status], "duration_ms", r.elapsed.Milliseconds())
		if r.err != nil {
			end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("running %s: %v", r.run.Hook, r.err)}
			return hookVerdict{}, &halt{end: end, rest: domain.NotRunInterrupted}
		}
		if r.run.Hook.Event == domain.HookTurnEnd && r.run.Ran() {
			rn.noteCheckHook(r.run.Hook)
		}
		switch {
		case r.run.Status == domain.HookCancelled:
			cancelled = true
		case r.run.Status == domain.HookFailed, !r.run.Ran() && failClosed:
			verdict.failed = append(verdict.failed, r.run)
		case r.run.Status == domain.HookAsked:
			verdict.asked = append(verdict.asked, r.run)
		}
	}
	text := ""
	if len(verdict.failed) > 0 && !cancelled {
		text = message(verdict.failed)
	}
	last := -1
	for i, r := range results {
		if text != "" && r.run.Status == domain.HookFailed {
			last = i
		}
	}
	for i, r := range results {
		own := ""
		if i == last {
			own = text
		}
		rec := hookRecord(r.run, own)
		if err := rn.record(rec); err != nil {
			return hookVerdict{}, &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
		if err := rn.emit(domain.Event{Kind: domain.EventHookRun, CallID: in.CallID, Hook: r.run}); err != nil {
			return hookVerdict{}, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
		if text := r.run.IgnoredDecision(); text != "" {
			if err := rn.emit(domain.Event{Kind: domain.EventNotice, CallID: in.CallID, Text: text}); err != nil {
				return hookVerdict{}, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
			}
		}
		if r.run.Status == domain.HookPassed || r.run.Status == domain.HookCancelled || r.run.Ran() || failClosed {
			continue
		}
		if in.Event == domain.HookTurnEnd {
			rn.unfinishedChecks = append(rn.unfinishedChecks, r.run)
		}
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, CallID: in.CallID, Text: r.run.Warning()}); err != nil {
			return hookVerdict{}, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	if cancelled {
		return hookVerdict{}, &halt{end: domain.CancelledEnd(), rest: domain.NotRunCancelled}
	}
	if text != "" {
		rn.sayFrom(conversation.SpeakerProgram, text)
	}
	return verdict, nil
}

func (rn *run) noteCheckHook(hook domain.Hook) {
	same := func(h domain.Hook) bool { return slices.Equal(h.Command, hook.Command) }
	if !slices.ContainsFunc(rn.checkHooks, same) {
		rn.checkHooks = append(rn.checkHooks, hook)
	}
}

func (rn *run) turnEnd() (domain.RunEnd, bool) {
	if !rn.worked.Load() || rn.hasJob() {
		return domain.RunEnd{Reason: domain.EndFinished}, false
	}
	rn.unfinishedChecks = nil
	if rn.builderChecksHold() {
		return domain.RunEnd{Reason: domain.EndFinished}, false
	}
	verdict, h := rn.runHooks(rn.hookInput(domain.HookTurnEnd), false, func(failed []domain.HookRun) string {
		if rn.sentBack == domain.MaxHookSendBacks {
			return ""
		}
		return domain.HookSendBack(failed, rn.sentBack+1)
	})
	failed := verdict.failed
	rn.noteBuilderChecks(h == nil && len(failed) == 0 && len(rn.unfinishedChecks) == 0)
	switch {
	case h != nil:
		return h.end, false
	case len(failed) == 0 && len(rn.unfinishedChecks) > 0 && rn.cfg.ChecksMustFinish && !rn.expectsNews():
		return domain.UnfinishedChecksEnd(rn.unfinishedChecks), false
	case len(failed) == 0:
		return domain.RunEnd{Reason: domain.EndFinished}, false
	case rn.sentBack == domain.MaxHookSendBacks:
		return domain.HookLimitEnd(failed[0].Hook), false
	}
	rn.sentBack++
	return domain.RunEnd{}, true
}

func (rn *run) toolHookInput(event domain.HookEvent, call conversation.ToolCall, prepared domain.PreparedCall) domain.HookInput {
	in := rn.hookInput(event)
	in.CallID, in.Tool, in.ToolInput, in.Action = call.ID, prepared.Tool, call.Input, prepared.Action
	if prepared.Tool != call.Name && prepared.Action.Kind == permission.ActionMCP {
		in.ToolInput = []byte(prepared.Action.MCP.Arguments)
	}
	return in
}

func noHookMessage([]domain.HookRun) string { return "" }

type beforeCall struct {
	questions []string
	blocked   bool
	out       domain.Outcome
	halt      *halt
}

func (rn *run) beforeTool(call conversation.ToolCall, prepared domain.PreparedCall) beforeCall {
	verdict, h := rn.runHooks(rn.toolHookInput(domain.HookBeforeTool, call, prepared), true, noHookMessage)
	if h != nil {
		return beforeCall{blocked: true, out: notRun(h.rest), halt: h}
	}
	failed := verdict.failed
	if len(failed) == 0 {
		return beforeCall{questions: domain.HookQuestions(verdict.asked)}
	}
	stopped := func(end domain.RunEnd) beforeCall {
		return beforeCall{blocked: true, out: notRun(domain.NotRunInterrupted), halt: &halt{end: end, rest: domain.NotRunInterrupted}}
	}
	decision := permission.Decision{Allowed: false, Source: permission.SourceHook, Detail: domain.HookDetail(failed)}
	resolved := session.Entry{
		Type:     session.RecordApprovalResolved,
		CallID:   call.ID,
		Approval: session.Approval{Allowed: false, Source: string(decision.Source), Detail: decision.Detail},
	}
	if err := rn.record(resolved); err != nil {
		return stopped(journalEnd(err))
	}
	if err := rn.emit(domain.Event{Kind: domain.EventDecision, CallID: call.ID, Action: prepared.Action, Decision: decision}); err != nil {
		return stopped(outputError(err))
	}
	return beforeCall{blocked: true, out: domain.Outcome{Status: domain.StatusNotRun, NotRun: domain.NotRunDenied, Content: domain.HookBlocked(failed), IsError: true}}
}

func (rn *run) afterTool(call conversation.ToolCall, prepared domain.PreparedCall, out *domain.Outcome) *halt {
	in := rn.toolHookInput(domain.HookAfterTool, call, prepared)
	if len(rn.hooksFor(in)) > 0 {
		if !rn.changing.take(rn.ctx) {
			return &halt{end: domain.CancelledEnd(), rest: domain.NotRunCancelled}
		}
		defer rn.changing.give()
	}
	verdict, h := rn.runHooks(in, false, noHookMessage)
	if len(verdict.failed) > 0 {
		*out = out.WithSavedNote().Append("\n\n" + domain.HookAfterFailed(verdict.failed))
	}
	if out.SinceEdit != nil && len(rn.hooksFor(in)) > 0 {
		if note := out.SinceEdit(); note != "" {
			out.Content += "\n\n" + note
		}
	}
	return h
}

func hookRecord(res domain.HookRun, text string) session.Entry {
	if res.Status == domain.HookPassed {
		res.Output, res.Truncated = "", false
	}
	return session.Entry{
		Type:   session.RecordHookRun,
		CallID: res.CallID,
		Text:   text,
		Hook: session.HookRecord{
			Event:       string(res.Hook.Event),
			Command:     slices.Clone(res.Hook.Command),
			Status:      hookStatuses[res.Status],
			ExitCode:    res.ExitCode,
			HasExitCode: res.HasExitCode,
			Truncated:   res.Truncated,
			Output:      res.Output,
		},
	}
}
