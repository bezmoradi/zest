package services

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type halt struct {
	end  domain.RunEnd
	rest domain.NotRunReason
}

var notRunText = map[domain.NotRunReason]string{
	domain.NotRunLimit:       "Not run (limit): the run reached a limit before this call started, so it never ran.",
	domain.NotRunCancelled:   "Not run (cancelled): the user cancelled the run before this call started, so it never ran.",
	domain.NotRunDenied:      "Not run (denied): the user or the approval policy declined this call, so it never ran.",
	domain.NotRunNoChannel:   "Not run (no-approval-channel): this call needed approval and nobody could give it in this non-interactive run, so it never ran.",
	domain.NotRunInterrupted: "Not run (interrupted): the run stopped before this call was decided or started, so it never ran.",
}

func notRun(reason domain.NotRunReason) domain.Outcome {
	return domain.Outcome{Status: domain.StatusNotRun, NotRun: reason, Content: notRunText[reason], IsError: true}
}

func (rn *run) noChannelCall(detail string) domain.Outcome {
	out := notRun(domain.NotRunNoChannel)
	if rn.cfg.NeverAsks != "" {
		out.Content = "Not run (no-approval-channel): this call needed approval, and " + rn.cfg.NeverAsks + ", so it never ran."
	} else if hold, ok := permission.AutopilotHold(detail); ok {
		out.Content = "Not run (no-approval-channel): " + hold + ", and nobody could approve it in this non-interactive run, so it never ran."
	}
	return out
}

func refusedByRule(detail string) domain.Outcome {
	out := notRun(domain.NotRunDenied)
	if detail == permission.DenyNestingDetail {
		out.Content = fmt.Sprintf("Not run (denied): the command nests more than %d shell strings (bash -c, sh -c, eval), deeper than permissions.deny checks, so it never ran.", permission.MaxShellDepth)
		return out
	}
	out.Content = "Not run (denied): the user's rule " + detail + " in permissions.deny refused this command, so it never ran."
	return out
}

func cancelledCall() (domain.Outcome, *halt) {
	return notRun(domain.NotRunCancelled), &halt{end: cancelledEnd(), rest: domain.NotRunCancelled}
}

func rejected(text string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusRejected, Content: text, IsError: true}
}

func notRunResults(calls []conversation.ToolCall, reason domain.NotRunReason) []conversation.ToolResult {
	out := notRun(reason)
	results := make([]conversation.ToolResult, 0, len(calls))
	for _, c := range calls {
		results = append(results, conversation.ToolResult{CallID: c.ID, Content: out.Content, IsError: out.IsError})
	}
	return results
}

func (rn *run) runCalls(resp conversation.Response) (domain.RunEnd, bool) {
	calls := resp.Message.ToolCalls()
	results := make([]conversation.ToolResult, 0, len(calls))
	var h *halt
	for i, call := range calls {
		var out domain.Outcome
		if h != nil {
			out = notRun(h.rest)
		} else {
			out, h = rn.call(resp, call, calls[i+1:])
			rn.noteRepeat(call, out)
			out = out.WithSavedNote()
		}
		out = out.WithoutKeys(rn.cfg.HiddenKeys)
		if err := rn.recordResult(call.ID, out); err != nil && h == nil {
			h = &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
		results = append(results, conversation.ToolResult{CallID: call.ID, Content: out.Content, IsError: out.IsError, Images: out.Images})
		err := rn.emit(domain.Event{Kind: domain.EventActionResult, CallID: call.ID, Outcome: out})
		if err != nil && h == nil {
			h = &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	rn.messages = append(rn.messages, conversation.ToolResults(results))
	if h != nil {
		return h.end, true
	}
	return domain.RunEnd{}, false
}

func (rn *run) toolNames() string {
	specs := rn.deps.Tools.Specs()
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return strings.Join(names, ", ")
}

func (rn *run) call(resp conversation.Response, call conversation.ToolCall, later []conversation.ToolCall) (domain.Outcome, *halt) {
	if rn.ctx.Err() != nil {
		return cancelledCall()
	}
	if kind := rn.budget.BeforeToolCall(); kind != domain.LimitNone {
		return notRun(domain.NotRunLimit), &halt{end: rn.limitEnd(kind), rest: domain.NotRunLimit}
	}
	if h := rn.repeatStop(call); h != nil {
		return notRun(domain.NotRunLimit), h
	}
	rn.budget.CountToolCall()

	tool, ok := rn.deps.Tools.Lookup(call.Name)
	if !ok {
		return rejected(fmt.Sprintf("unknown tool %q, so nothing ran; the tools are %s", call.Name, rn.toolNames())), nil
	}
	prepared, err := tool.Prepare(rn.ctx, call.ID, call.Input)
	if err != nil {
		if refused, ok := errors.AsType[*domain.RejectedError](err); ok {
			return rejected(refused.Text), nil
		}
		return rejected(fmt.Sprintf("invalid input for %s, so nothing ran: %v", call.Name, err)), nil
	}
	requested := session.Entry{Type: session.RecordToolRequested, CallID: call.ID, Tool: prepared.Tool, Action: actionRecord(prepared.Action)}
	if err := rn.record(requested); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}

	if err := rn.emit(domain.Event{Kind: domain.EventActionRequested, CallID: call.ID, Action: prepared.Action}); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	autopilot := rn.Autopilot()
	if out, h, blocked := rn.beforeTool(call, prepared); blocked {
		return out, h
	}
	asked := time.Now()
	decision, err := rn.decide(call.ID, prepared, autopilot, later)
	rn.trace("approval", "call_id", call.ID, "tool", prepared.Tool, "allowed", decision.Allowed, "source", string(decision.Source), "detail", decision.Detail, "waited_ms", since(asked))
	if err != nil {
		end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("deciding on call %s: %v", call.ID, err)}
		return notRun(domain.NotRunInterrupted), &halt{end: end, rest: domain.NotRunInterrupted}
	}
	resolved := session.Entry{
		Type:     session.RecordApprovalResolved,
		CallID:   call.ID,
		Approval: session.Approval{Allowed: decision.Allowed, Source: string(decision.Source), Detail: decision.Detail},
	}
	if err := rn.record(resolved); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}
	if err := rn.emit(domain.Event{Kind: domain.EventDecision, CallID: call.ID, Action: prepared.Action, Decision: decision}); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	if !decision.Allowed {
		switch decision.Source {
		case permission.SourceNoChannel:
			rn.noChannel++
			return rn.noChannelCall(decision.Detail), nil
		case permission.SourceCancelled:
			return cancelledCall()
		case permission.SourceDenyRule:
			return refusedByRule(decision.Detail), nil
		default:
			return notRun(domain.NotRunDenied), nil
		}
	}

	if rn.ctx.Err() != nil {
		return cancelledCall()
	}
	check := domain.DispatchCheck{Response: resp, CallID: call.ID, Registered: true, Prepared: true, Decision: decision}
	if !domain.MayDispatch(check) {
		end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("call %s failed the dispatch check", call.ID)}
		return notRun(domain.NotRunInterrupted), &halt{end: end, rest: domain.NotRunInterrupted}
	}
	if err := rn.recordSync(session.Entry{Type: session.RecordToolStarted, CallID: call.ID}); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}
	saved := &savedOutput{store: rn.deps.Outputs, sessionID: rn.cfg.SessionID, callID: call.ID}
	hooks := domain.ExecHooks{Launched: rn.recordLaunch(call.ID), Writing: rn.recordWriting(call.ID), SaveOutput: saved.save}
	if rn.deps.ExploreTools != nil && rn.deps.ExploreApprover != nil {
		hooks.Explore = rn.explore
	}
	prepared.HardenGit = decision.HardenGit
	started := time.Now()
	out, err := tool.Execute(rn.ctx, prepared, hooks)
	rn.trace("tool", "call_id", call.ID, "tool", prepared.Tool, "status", string(resultStatuses[out.Status]), "duration_ms", since(started))
	if h := rn.noteSaved(call.ID, saved, &out); h != nil {
		return out, h
	}
	if err != nil {
		end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("running call %s: %v", call.ID, err)}
		if out.Status != 0 {
			return out, &halt{end: end, rest: domain.NotRunInterrupted}
		}
		return notRun(domain.NotRunInterrupted), &halt{end: end, rest: domain.NotRunInterrupted}
	}
	rn.unasked = domain.AddUnasked(rn.unasked, prepared.Action.Kind, decision)
	if rn.ctx.Err() != nil {
		return out, &halt{end: cancelledEnd(), rest: domain.NotRunCancelled}
	}
	h := rn.afterTool(call, prepared, &out)
	return out, h
}

func (rn *run) noteSaved(callID string, saved *savedOutput, out *domain.Outcome) *halt {
	path, cut, err := saved.finish()
	if err != nil {
		if emitErr := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.SavedOutputWarning(callID, err)}); emitErr != nil {
			return &halt{end: outputError(emitErr), rest: domain.NotRunInterrupted}
		}
		return nil
	}
	if path != "" && out.Truncated {
		out.SavedNote = domain.SavedOutputNote(path, cut, rn.cfg.ReadTool)
	}
	return nil
}

func (rn *run) decide(callID string, prepared domain.PreparedCall, autopilot bool, later []conversation.ToolCall) (permission.Decision, error) {
	req := permission.ApprovalRequest{
		CallID:               callID,
		Action:               prepared.Action,
		SessionRoot:          rn.cfg.SessionRoot,
		SavedOutput:          rn.cfg.SavedOutput,
		OutcomeUnknownRepeat: rn.repeatsUnknown(prepared.Action),
		Autopilot:            autopilot,
		Later:                func() []permission.ApprovalRequest { return rn.lookahead(later, autopilot) },
	}
	decision, err := rn.deps.Approver.Decide(rn.ctx, req)
	switch {
	case err == nil:
		return decision, nil
	case errors.Is(err, permission.ErrNoChannel):
		return permission.Decision{Source: permission.SourceNoChannel, Detail: err.Error()}, nil
	case errors.Is(err, permission.ErrPromptCancelled) || rn.ctx.Err() != nil:
		return permission.Decision{Source: permission.SourceCancelled, Detail: err.Error()}, nil
	default:
		return permission.Decision{}, err
	}
}
