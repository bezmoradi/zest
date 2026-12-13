package services

import (
	"fmt"
	"slices"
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
}

func (rn *run) hookInput(event domain.HookEvent) domain.HookInput {
	return domain.HookInput{Event: event, SessionID: rn.cfg.SessionID, SessionRoot: rn.cfg.SessionRoot}
}

func (rn *run) runHooks(in domain.HookInput, failClosed bool, sendBack func(domain.HookRun) string) (*domain.HookRun, *halt) {
	for _, hook := range rn.cfg.Hooks {
		if hook.Event != in.Event {
			continue
		}
		if rn.ctx.Err() != nil {
			return nil, &halt{end: cancelledEnd(), rest: domain.NotRunCancelled}
		}
		if rn.deps.Hooks == nil {
			end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("can't run %s: no hook runner is set up", hook)}
			return nil, &halt{end: end, rest: domain.NotRunInterrupted}
		}
		start := session.Entry{Type: session.RecordHookStarted, CallID: in.CallID, Hook: session.HookRecord{Event: string(hook.Event), Command: slices.Clone(hook.Command)}}
		if err := rn.recordSync(start); err != nil {
			return nil, &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
		started := time.Now()
		res, err := rn.deps.Hooks.Run(rn.ctx, hook, in)
		rn.trace("hook", "call_id", in.CallID, "event", string(hook.Event), "command", hook.Command, "status", hookStatuses[res.Status], "duration_ms", since(started))
		if err != nil {
			end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("running %s: %v", hook, err)}
			return nil, &halt{end: end, rest: domain.NotRunInterrupted}
		}
		res.Hook, res.CallID = hook, in.CallID
		text := ""
		if res.Status == domain.HookFailed {
			text = sendBack(res)
		}
		if err := rn.record(hookRecord(res, text)); err != nil {
			return nil, &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
		if err := rn.emit(domain.Event{Kind: domain.EventHookRun, CallID: in.CallID, Hook: res}); err != nil {
			return nil, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
		switch {
		case res.Status == domain.HookPassed:
			continue
		case res.Status == domain.HookCancelled:
			return nil, &halt{end: cancelledEnd(), rest: domain.NotRunCancelled}
		case !res.Ran() && !failClosed:
			if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: res.Warning()}); err != nil {
				return nil, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
			}
			continue
		}
		if text != "" {
			rn.messages = append(rn.messages, conversation.UserMessage(text, nil))
		}
		return &res, nil
	}
	return nil, nil
}

func (rn *run) turnEnd() (domain.RunEnd, bool) {
	failed, h := rn.runHooks(rn.hookInput(domain.HookTurnEnd), false, func(res domain.HookRun) string {
		if rn.sentBack == domain.MaxHookSendBacks {
			return ""
		}
		return res.SendBack(rn.sentBack + 1)
	})
	switch {
	case h != nil:
		return h.end, false
	case failed == nil:
		return domain.RunEnd{Reason: domain.EndFinished}, false
	case rn.sentBack == domain.MaxHookSendBacks:
		return domain.HookLimitEnd(failed.Hook), false
	}
	rn.sentBack++
	return domain.RunEnd{}, true
}

func (rn *run) beforeTool(call conversation.ToolCall, prepared domain.PreparedCall, mode permission.EditMode) (domain.Outcome, *halt, bool) {
	in := rn.hookInput(domain.HookBeforeTool)
	in.CallID, in.Tool, in.ToolInput, in.Action = call.ID, prepared.Tool, call.Input, prepared.Action
	failed, h := rn.runHooks(in, true, func(domain.HookRun) string { return "" })
	if h != nil {
		return notRun(h.rest), h, true
	}
	if failed == nil {
		return domain.Outcome{}, nil, false
	}
	decision := permission.Decision{Allowed: false, Source: permission.SourceHook, Detail: failed.Detail()}
	resolved := session.Entry{
		Type:     session.RecordApprovalResolved,
		CallID:   call.ID,
		Approval: session.Approval{Allowed: false, Source: domain.JournalSource(decision, mode), Detail: decision.Detail},
	}
	if err := rn.record(resolved); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}, true
	}
	if err := rn.emit(domain.Event{Kind: domain.EventDecision, CallID: call.ID, Action: prepared.Action, Decision: decision}); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}, true
	}
	return domain.Outcome{Status: domain.StatusNotRun, NotRun: domain.NotRunDenied, Content: failed.Blocked(), IsError: true}, nil, true
}

func hookRecord(res domain.HookRun, text string) session.Entry {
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
