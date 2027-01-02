package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const unknownToolName = "(unknown)"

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

func (rn *run) noChannelCall(d permission.Decision) domain.Outcome {
	out := notRun(domain.NotRunNoChannel)
	hold, held := permission.AutopilotHold(d.Detail)
	needed := permission.AsksAlso("this call needed approval", d.HookQuestion)
	switch {
	case rn.cfg.NeverAsks != "":
		out.Content = "Not run (no-approval-channel): " + needed + ", and " + rn.cfg.NeverAsks + ", so it never ran."
	case held:
		out.Content = "Not run (no-approval-channel): " + permission.AsksAlso(hold, d.HookQuestion) + ", and nobody could approve it in this non-interactive run, so it never ran."
	case d.HookQuestion != "":
		out.Content = "Not run (no-approval-channel): " + needed + ", and nobody could give it in this non-interactive run, so it never ran."
	}
	return out
}

func declined(d permission.Decision) domain.Outcome {
	out := notRun(domain.NotRunDenied)
	if d.HookQuestion != "" {
		out.Content = "Not run (denied): " + d.HookQuestion + ", and the user said no, so it never ran."
	}
	return out
}

func refusedByRule(detail string) domain.Outcome {
	out := notRun(domain.NotRunDenied)
	if detail == permission.DenyNestingDetail {
		out.Content = fmt.Sprintf("Not run (denied): the command nests more than %d shell strings (bash -c, sh -c, eval), deeper than permissions.deny checks, so it never ran.", permission.MaxShellDepth)
		return out
	}
	if detail == permission.DenyEffortDetail {
		out.Content = "Not run (denied): the command is too long or too nested for permissions.deny to check, so it never ran. Split it into shorter commands."
		return out
	}
	out.Content = "Not run (denied): the user's rule " + detail + " in permissions.deny refused this command, so it never ran."
	return out
}

func refusedInZestFolders(detail string) domain.Outcome {
	out := notRun(domain.NotRunDenied)
	out.Content = "Not run (denied): the path is " + detail + ", which hold its API key, its config and your sessions, so it never ran."
	return out
}

func refusedInReview(why string) domain.Outcome {
	out := notRun(domain.NotRunDenied)
	out.Content = "Not run (denied): a review never asks the user, and Zest refused this call: " + why + ". It never ran; the report names it to the user."
	return out
}

func refusedByDecision(d permission.Decision) bool {
	return !d.Allowed && d.Source != permission.SourceCancelled && d.Source != permission.SourceNoChannel
}

func cancelledCall() (domain.Outcome, *halt) {
	return notRun(domain.NotRunCancelled), &halt{end: domain.CancelledEnd(), rest: domain.NotRunCancelled}
}

func unnamedAction(call conversation.ToolCall) permission.Action {
	return permission.Action{Tool: call.Name}
}

func unnamed(call conversation.ToolCall, text string) domain.RejectedError {
	return domain.RejectedError{Text: text, Action: unnamedAction(call)}
}

func (rn *run) refuse(call conversation.ToolCall, refused domain.RejectedError) (*admittedCall, domain.Outcome, *halt) {
	if err := rn.showRefused(call, refused.Action); err != nil {
		return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	return nil, domain.Outcome{Status: domain.StatusRejected, Content: refused.Text, Summary: refused.Reason, IsError: true, Correctable: !refused.Lasting}, nil
}

func (rn *run) showRefused(call conversation.ToolCall, action permission.Action) error {
	rn.shown[call.ID] = true
	return rn.emit(domain.Event{Kind: domain.EventActionRefused, CallID: call.ID, Action: action})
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
	rn.replies++
	rn.reply = rn.id + "/" + strconv.Itoa(rn.replies)
	rn.shown = map[string]bool{}
	results := make([]conversation.ToolResult, 0, len(calls))
	var h *halt
	finish := func(call conversation.ToolCall, out domain.Outcome, ran bool) {
		if ran && !out.Started {
			rn.noteRepeat(call, out)
			out = out.WithSavedNote()
		}
		out = out.WithoutKeys(rn.cfg.HiddenKeys())
		if out.Status == domain.StatusNotRun && !rn.shown[call.ID] {
			if err := rn.showUnrun(call); err != nil && h == nil {
				h = &halt{end: outputError(err), rest: domain.NotRunInterrupted}
			}
		}
		if err := rn.recordResult(call.ID, out); err != nil && h == nil {
			h = &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
		results = append(results, resultRecord(out).ToolResult(call))
		err := rn.emit(domain.Event{Kind: domain.EventActionResult, CallID: call.ID, Outcome: out})
		if err != nil && h == nil {
			h = &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	for i := 0; i < len(calls); {
		if taken, ok := rn.findings.take(calls[i]); ok {
			results = append(results, taken)
			i++
			continue
		}
		if h != nil {
			out := notRun(h.rest)
			rn.traceUnrun(calls[i], out)
			finish(calls[i], out, false)
			i++
			continue
		}
		n, asking := rn.exploreCalls(calls[i:])
		if n > 1 && !rn.cfg.OneAtATime {
			outs, ran, halts := rn.callsTogether(resp, calls[i:i+n], calls[i+n:])
			for k, out := range outs {
				if h == nil {
					h = halts[k]
				}
				finish(calls[i+k], out, ran[k])
			}
			i += n
			continue
		}
		rn.helpersLeft = max(asking-1, 0)
		var out domain.Outcome
		out, h = rn.call(resp, calls[i], calls[i+1:])
		finish(calls[i], out, true)
		i++
	}
	rn.say(conversation.ToolResults(results))
	if h != nil {
		return h.end, true
	}
	rn.snapshotAfterCalls()
	return domain.RunEnd{}, false
}

func (rn *run) canExplore() bool {
	return rn.deps.ExploreTools != nil && rn.deps.ExploreApprover != nil
}

func (rn *run) exploreCalls(calls []conversation.ToolCall) (n, asking int) {
	if !rn.canExplore() {
		return 0, 0
	}
	for _, c := range calls {
		tool, ok := rn.deps.Tools.Lookup(c.Name)
		if !ok {
			break
		}
		prepared, err := tool.Prepare(rn.ctx, c.ID, c.Input)
		if err != nil || prepared.Action.Kind != permission.ActionExplore {
			break
		}
		n++
		if prepared.Action.HelperOp != permission.HelperClose {
			asking++
		}
	}
	return n, asking
}

func (rn *run) callsTogether(resp conversation.Response, batch, later []conversation.ToolCall) ([]domain.Outcome, []bool, []*halt) {
	outs := make([]domain.Outcome, len(batch))
	ran := make([]bool, len(batch))
	halts := make([]*halt, len(batch))
	admitted := make([]*admittedCall, len(batch))
	var stop *halt
	for k, call := range batch {
		if stop != nil {
			outs[k] = notRun(stop.rest)
			rn.traceUnrun(call, outs[k])
			continue
		}
		ran[k] = true
		admitted[k], outs[k], halts[k] = rn.admit(resp, call, slices.Concat(batch[k+1:], later))
		stop = halts[k]
	}
	ctx, cancel := context.WithCancelCause(rn.ctx)
	defer cancel(nil)
	rn.usageMu.Lock()
	rn.stopHelpers = cancel
	rn.usageMu.Unlock()
	runs := make([]toolRun, len(batch))
	var wg sync.WaitGroup
	for k, a := range admitted {
		if a != nil {
			wg.Go(func() { runs[k] = rn.runTool(ctx, a) })
		}
	}
	wg.Wait()
	rn.usageMu.Lock()
	rn.stopHelpers = nil
	rn.usageMu.Unlock()
	for k, a := range admitted {
		if a != nil {
			outs[k], halts[k] = rn.finishTool(a, runs[k])
		}
	}
	return outs, ran, halts
}

func (rn *run) toolNames() string {
	names := rn.usableTools(rn.deps.Tools.Specs(), rn.mode(), rn.webNow())
	if rn.findings != nil {
		names += ", " + domain.FindingsTool
	}
	return names
}

type admittedCall struct {
	id         string
	call       conversation.ToolCall
	tool       ports.Tool
	prepared   domain.PreparedCall
	decision   permission.Decision
	background bool
}

type toolRun struct {
	out     domain.Outcome
	err     error
	saved   *savedOutput
	started time.Time
	filters []domain.ActiveExtension
	commits committing
}

func (rn *run) call(resp conversation.Response, call conversation.ToolCall, later []conversation.ToolCall) (domain.Outcome, *halt) {
	a, out, h := rn.admit(resp, call, later)
	if a == nil {
		return out, h
	}
	return rn.finishTool(a, rn.runTool(rn.ctx, a))
}

func (rn *run) admit(resp conversation.Response, call conversation.ToolCall, later []conversation.ToolCall) (*admittedCall, domain.Outcome, *halt) {
	var denied bool
	a, out, h := rn.admitCall(resp, call, later, &denied)
	if a == nil && !denied {
		rn.traceUnrun(call, out)
	}
	return a, out, h
}

func (rn *run) traceUnrun(call conversation.ToolCall, out domain.Outcome) {
	name := call.Name
	if _, ok := rn.deps.Tools.Lookup(name); !ok {
		name = unknownToolName
	}
	rn.trace("tool", "call_id", call.ID, "tool", name, "status", string(resultStatus(out)), "duration_ms", int64(0),
		"arguments", rn.tracedArguments(call),
		"result", contracts.Content(func() any { return out.WithoutKeys(rn.cfg.HiddenKeys()).Content }))
}

func (rn *run) admitCall(resp conversation.Response, call conversation.ToolCall, later []conversation.ToolCall, denied *bool) (*admittedCall, domain.Outcome, *halt) {
	if rn.ctx.Err() != nil {
		out, h := cancelledCall()
		return nil, out, h
	}
	if kind := rn.budget.BeforeToolCall(); kind != domain.LimitNone {
		return nil, notRun(domain.NotRunLimit), &halt{end: rn.limitEnd(kind), rest: domain.NotRunLimit}
	}
	if h := rn.repeatStop(call); h != nil {
		return nil, notRun(domain.NotRunLimit), h
	}
	rn.budget.CountToolCall()

	tool, ok := rn.deps.Tools.Lookup(call.Name)
	if !ok {
		return rn.refuse(call, unnamed(call, domain.UnknownToolRefusal(call.Name, rn.toolNames())))
	}
	if !rn.mode().Allows(tool.Spec()) {
		return rn.refuse(call, unnamed(call, domain.ModeRefusal(call.Name, rn.mode(), rn.toolNames())))
	}
	prepared, err := tool.Prepare(rn.ctx, call.ID, call.Input)
	if err != nil {
		if refused, ok := errors.AsType[*domain.RejectedError](err); ok {
			return rn.refuse(call, *refused)
		}
		return rn.refuse(call, unnamed(call, fmt.Sprintf("invalid input for %s, so nothing ran: %v", call.Name, err)))
	}
	if prepared.Action.Kind == permission.ActionExplore && prepared.Action.HelperOp == permission.HelperAsk {
		prepared.Action.Helper = rn.helpers.newID()
	}
	if prepared.Action.Kind == permission.ActionExtension {
		prepared.Action.Extension.ReadOnly = rn.readOnlyRun
	}
	if rn.readOnlyRun && !domain.ReadOnlyAction(prepared.Action) {
		return rn.refuse(call, domain.RejectedError{Text: domain.ReadOnlyRefusal(call.Name, prepared.Action, rn.toolNames()), Action: prepared.Action})
	}
	if prepared.Action.Kind == permission.ActionBuild {
		refused, err := rn.refusesBuild()
		if err != nil {
			return nil, notRun(domain.NotRunInterrupted), haltFor(&outputFailure{err})
		}
		if refused.Text != "" {
			refused.Action = prepared.Action
			return rn.refuse(call, refused)
		}
	}
	requested := session.Entry{Type: session.RecordToolRequested, CallID: call.ID, Tool: prepared.Tool, Action: actionRecord(prepared.Action)}
	if err := rn.record(requested); err != nil {
		return nil, notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}

	changes := rn.snapshotsOn() && rn.changesFiles(prepared.Action)
	var notice string
	if changes {
		var err error
		if notice, err = rn.startTask(); err != nil {
			return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	rn.shown[call.ID] = true
	if err := rn.emit(domain.Event{Kind: domain.EventActionRequested, CallID: call.ID, Action: prepared.Action}); err != nil {
		return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	if notice != "" {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice, Own: undoHints}); err != nil {
			return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	if changes && rn.hasHooks(domain.HookBeforeTool) {
		if err := rn.recordTaskBefore(true); err != nil {
			return nil, notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
	}
	covered := rn.cfg.BeforeChange != nil && rn.changesFiles(prepared.Action)
	if covered && rn.hasHooks(domain.HookBeforeTool) {
		if err := rn.cfg.BeforeChange(); err != nil {
			return nil, notRun(domain.NotRunInterrupted), haltFor(err)
		}
	}
	autopilot := rn.Autopilot()
	before := rn.beforeTool(call, prepared)
	if before.blocked {
		return nil, before.out, before.halt
	}
	out, h, warned, blocked := rn.checkCall(call, prepared)
	if blocked {
		return nil, out, h
	}
	autopilot = autopilot && rn.Autopilot()
	asked := time.Now()
	decision, err := rn.decide(call.ID, prepared, autopilot, before.questions, warningLines(warned), later)
	*denied = err == nil && refusedByDecision(decision)
	rn.trace("approval", "call_id", call.ID, "tool", prepared.Tool, "allowed", decision.Allowed, "denied", *denied, "source", string(decision.Source), "detail", decision.Detail, "waited_ms", since(asked))
	if err != nil {
		end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("couldn't decide whether a call may run: %v", err)}
		return nil, notRun(domain.NotRunInterrupted), &halt{end: end, rest: domain.NotRunInterrupted}
	}
	if err := rn.emitWarnings(warned, decision.Prompted); err != nil {
		return nil, notRun(domain.NotRunInterrupted), haltFor(err)
	}
	resolved := session.Entry{
		Type:     session.RecordApprovalResolved,
		CallID:   call.ID,
		Approval: session.Approval{Allowed: decision.Allowed, Source: string(decision.Source), Detail: decision.Detail, Reason: decision.Reason},
	}
	if err := rn.record(resolved); err != nil {
		return nil, notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}
	if err := rn.emit(domain.Event{Kind: domain.EventDecision, CallID: call.ID, Action: prepared.Action, Decision: decision}); err != nil {
		return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	if decision.Notice != "" {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, CallID: call.ID, Text: decision.Notice}); err != nil {
			return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	if !decision.Allowed {
		switch decision.Source {
		case permission.SourceNoChannel:
			rn.noChannel++
			return nil, rn.noChannelCall(decision), nil
		case permission.SourceCancelled:
			out, h := cancelledCall()
			return nil, out, h
		case permission.SourceDenyRule:
			return nil, refusedByRule(decision.Detail), nil
		case permission.SourceZestFolders:
			return nil, refusedInZestFolders(decision.Detail), nil
		case permission.SourceReview:
			return nil, refusedInReview(decision.Detail), nil
		default:
			return nil, declined(decision), nil
		}
	}

	if rn.ctx.Err() != nil {
		out, h := cancelledCall()
		return nil, out, h
	}
	check := domain.DispatchCheck{Response: resp, CallID: call.ID, Registered: true, Prepared: true, Decision: decision}
	if !domain.MayDispatch(check) {
		end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("call %s failed the dispatch check", call.ID)}
		return nil, notRun(domain.NotRunInterrupted), &halt{end: end, rest: domain.NotRunInterrupted}
	}
	if changes && decision.Source == permission.SourceUser {
		if err := rn.retakeBefore(); err != nil {
			return nil, notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
	}
	if changes {
		if err := rn.recordTaskBefore(true); err != nil {
			return nil, notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
		}
	}
	if covered {
		if err := rn.cfg.BeforeChange(); err != nil {
			return nil, notRun(domain.NotRunInterrupted), haltFor(err)
		}
	}
	record := rn.recordSync
	if syncedBeforeEffect(prepared.Action) {
		record = rn.record
	}
	if err := record(session.Entry{Type: session.RecordToolStarted, CallID: call.ID}); err != nil {
		return nil, notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}
	rn.worked.Store(true)
	return &admittedCall{id: call.ID, call: call, tool: tool, prepared: prepared, decision: decision, background: changes && prepared.Action.Background && rn.task != nil && rn.task.before != ""}, domain.Outcome{}, nil
}

func (rn *run) showUnrun(call conversation.ToolCall) error {
	tool, ok := rn.deps.Tools.Lookup(call.Name)
	if !ok {
		return rn.showRefused(call, unnamedAction(call))
	}
	prepared, err := tool.Prepare(context.WithoutCancel(rn.ctx), call.ID, call.Input)
	if refused, ok := errors.AsType[*domain.RejectedError](err); ok {
		return rn.showRefused(call, refused.Action)
	}
	if err != nil {
		return rn.showRefused(call, unnamedAction(call))
	}
	rn.shown[call.ID] = true
	return rn.emit(domain.Event{Kind: domain.EventActionRequested, CallID: call.ID, Action: prepared.Action})
}

func (rn *run) runTool(ctx context.Context, a *admittedCall) toolRun {
	filters := rn.filtersFor(a.prepared.Tool)
	saved := &savedOutput{store: rn.deps.Outputs, sessionID: rn.cfg.SessionID, callID: a.id, original: len(filters) > 0}
	hooks := domain.ExecHooks{Launched: rn.recordLaunch(a.id), Writing: rn.recordWriting(a.id), SaveOutput: saved.save, Steered: rn.steered(), Capture: captureFor(filters), Scope: rn.doorScope(a.id, domain.KindTool, a.prepared.Tool)}
	hooks.AskUser = rn.askUser
	if rn.canExplore() {
		hooks.Explore = rn.explore
	}
	if rn.builderRun {
		hooks.BuildDiff = rn.buildDiff
		hooks.Build = func(ctx context.Context, callID string, action permission.Action) domain.BuildResult {
			return rn.build(ctx, callID, a.call.Input, action)
		}
		if rn.cfg.BuildsAside {
			hooks.Correct = rn.correct
		}
	}
	if h := rn.currentHandoff(); h != nil {
		hooks.Report = h.receive
	}
	if a.background {
		hooks.Ended = rn.backgroundEnded(a.id)
	}
	keeper := rn.doors
	hooks.Doors = domain.DoorHooks{Exec: keeper.Exec, File: keeper.File, Model: keeper.Model, Ask: keeper.Ask, Record: keeper.Record}
	prepared := a.prepared
	prepared.HardenGit = a.decision.HardenGit
	rn.trace("tool_start", "call_id", a.id, "tool", a.prepared.Tool)
	commits := rn.watchCommits(a)
	edits := a.prepared.Action.Kind == permission.ActionEdit && rn.changing.take(ctx)
	started := time.Now()
	out, err := a.tool.Execute(ctx, prepared, hooks)
	if edits {
		rn.changing.give()
	}
	if a.background && (err != nil || out.Status != domain.StatusCompleted) {
		rn.mu.Lock()
		rn.forgetBackground(rn.id, a.id)
		rn.mu.Unlock()
	}
	if out.Extension != nil {
		err = errors.Join(err, rn.doorsEnded(hooks.Scope, out.Extension.Entry))
	}
	return toolRun{out: out, err: err, saved: saved, started: started, filters: filters, commits: commits}
}

func (rn *run) finishTool(a *admittedCall, r toolRun) (domain.Outcome, *halt) {
	out, err := r.out, r.err
	if err != nil && out.Status == 0 {
		out = notRun(domain.NotRunInterrupted)
	}
	rn.noteBuilderWork(a.prepared.Action, out)
	rn.trace("tool", "call_id", a.id, "tool", a.prepared.Tool, "status", string(resultStatus(out)), "duration_ms", since(r.started),
		"arguments", rn.tracedArguments(a.call),
		"result", contracts.Content(func() any { return out.WithoutKeys(rn.cfg.HiddenKeys()).Content }))
	if err := rn.emitHelperEvents(a.id); err != nil {
		return out, haltFor(err)
	}
	if len(r.filters) > 0 {
		if h := rn.filterOutcome(a, r, err, &out); h != nil {
			return out, h
		}
	} else if h := rn.noteSaved(a.id, r.saved, &out); h != nil {
		return out, h
	}
	if h := rn.nameCommitted(a.id, r.commits); h != nil {
		return out, h
	}
	rn.noteUnsure(a.prepared.Action, out)
	out.Raw = nil
	if run := out.Extension; run != nil {
		out.Extension = nil
		if err := rn.noteExtensionRun(*run); err != nil {
			return out, haltFor(err)
		}
	}
	if _, ok := errors.AsType[*unsavedError](err); ok {
		return out, &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}
	if err != nil {
		return out, &halt{end: domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("running call %s: %v", a.id, err)}, rest: domain.NotRunInterrupted}
	}
	if a.prepared.Action.Kind == permission.ActionEdit && out.Status == domain.StatusCompleted {
		rn.noteEdited(a.prepared.Action.Edit.Path)
		rn.noteOutsideEdit(a.prepared.Action.Edit)
	}
	if !out.NeverStarted {
		rn.unasked = domain.AddUnasked(rn.unasked, a.prepared.Action.Kind, a.decision)
	}
	if out.Status == domain.StatusCompleted || out.Status == domain.StatusFailed {
		sent, err := rn.enterFolders(a.prepared.Action)
		if err != nil {
			return out, &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
		out.Instructions = sent
	}
	if rn.ctx.Err() != nil {
		return out, &halt{end: domain.CancelledEnd(), rest: domain.NotRunCancelled}
	}
	h := rn.afterTool(a.call, a.prepared, &out)
	out.SinceEdit = nil
	if h == nil && rn.builderLimit != domain.LimitNone {
		h = &halt{end: rn.limitEnd(rn.builderLimit), rest: domain.NotRunLimit}
	}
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
		out.SavedNote, out.SavedPath = domain.SavedOutputNote(path, cut), path
	}
	return nil
}

func (rn *run) decide(callID string, prepared domain.PreparedCall, autopilot bool, hookAsks, warnings []string, later []conversation.ToolCall) (permission.Decision, error) {
	req := permission.ApprovalRequest{
		CallID:               callID,
		Reply:                rn.reply,
		Action:               prepared.Action,
		SessionRoot:          rn.cfg.SessionRoot,
		SavedOutput:          rn.cfg.SavedOutput,
		OldChat:              rn.cfg.OldChat,
		OutcomeUnknownRepeat: rn.repeatsUnknown(prepared.Action),
		ToolChange:           rn.changedTools.change(prepared.Tool),
		Autopilot:            autopilot,
		HookAsks:             hookAsks,
		Warnings:             warnings,
		Later:                func() []permission.ApprovalRequest { return rn.lookahead(later, autopilot) },
	}
	decision, err := rn.deps.Approver.Decide(rn.ctx, req)
	switch {
	case err == nil:
		if req.ToolChange != permission.ToolUnchanged && decision.Allowed {
			rn.changedTools.reviewed(prepared.Tool)
		}
		return decision, nil
	case errors.Is(err, permission.ErrNoChannel):
		return permission.Decision{Source: permission.SourceNoChannel, Detail: err.Error()}, nil
	case errors.Is(err, permission.ErrPromptCancelled) || rn.ctx.Err() != nil:
		return permission.Decision{Source: permission.SourceCancelled, Detail: err.Error()}, nil
	default:
		return permission.Decision{}, err
	}
}

func syncedBeforeEffect(a permission.Action) bool {
	return a.Kind == permission.ActionCommand || a.Kind == permission.ActionEdit || a.Kind == permission.ActionBuild
}
