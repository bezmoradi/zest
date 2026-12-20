package services

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var errNoDoorCommands = errors.New("no command runner is set up for extensions' exec door")

type doorRequest struct {
	shown    int
	more     int
	refusals []doorRefusal
}

type doorRefusal struct {
	text  string
	count int
}

type doorKeeper struct {
	rn       *run
	mu       sync.Mutex
	requests map[string]*doorRequest
}

var _ ports.DoorKeeper = (*doorKeeper)(nil)

func (rn *run) doorKeeper() *doorKeeper {
	if rn.doors == nil {
		rn.doors = &doorKeeper{rn: rn, requests: map[string]*doorRequest{}}
	}
	return rn.doors
}

func (rn *run) doorScope(callID, kind, tool string) domain.DoorScope {
	return domain.DoorScope{
		SessionID: rn.cfg.SessionID, CallID: callID, Root: rn.cfg.SessionRoot, Kind: kind, Tool: tool,
		Closed: domain.ClosedDoors(kind, rn.readOnlyRun, rn.cfg.ChangesClosed || rn.builderRun),
	}
}

func requestKey(scope domain.DoorScope, entry string) string {
	return scope.CallID + "\x00" + scope.Kind + "\x00" + entry
}

func (k *doorKeeper) Exec(ctx context.Context, scope domain.DoorScope, x domain.DoorExec) (domain.DoorExecResult, error) {
	rn := k.rn
	use := domain.DoorUse{Entry: x.Entry, Kind: scope.Kind, CallID: scope.CallID, Door: permission.DoorExec, Argv: x.Argv, Dir: x.Dir}
	refuse := func(code, message, source string) (domain.DoorExecResult, error) {
		use.Error, use.Message, use.Decision = code, message, source
		return domain.DoorExecResult{Refused: &domain.DoorError{Code: code, Message: message}}, k.Record(ctx, scope, use)
	}
	line := x.Line()
	action := permission.Action{Kind: permission.ActionCommand, Tool: bashTool, Command: line}
	in := rn.hookInput(domain.HookBeforeTool)
	in.CallID, in.Tool, in.Action, in.Extension = scope.CallID, bashTool, action, x.Entry
	failed, h := rn.runHooks(in, true, noHookMessage)
	switch {
	case h != nil && h.end.Reason == domain.EndCancelled:
		return refuse(domain.DoorCancelled, "cancelled while the hooks ran", string(permission.SourceCancelled))
	case h != nil:
		return domain.DoorExecResult{}, errors.New(h.end.Message)
	case len(failed) > 0:
		return refuse(domain.DoorDenied, domain.HookDetail(failed), string(permission.SourceHook))
	}
	req := permission.ApprovalRequest{CallID: scope.CallID, Action: action, SessionRoot: rn.cfg.SessionRoot, Autopilot: rn.Autopilot(), Extension: scope.Asker(x.Entry)}
	decision, err := rn.deps.Approver.Decide(ctx, req)
	if err != nil {
		return domain.DoorExecResult{}, fmt.Errorf("deciding on %s's command %s: %w", x.Entry, line, err)
	}
	if !decision.Allowed {
		code := domain.DoorDenied
		if decision.Source == permission.SourceCancelled {
			code = domain.DoorCancelled
		}
		return refuse(code, refusalText(decision), string(decision.Source))
	}
	if rn.deps.DoorCommands == nil {
		return domain.DoorExecResult{}, errNoDoorCommands
	}
	ran, err := rn.deps.DoorCommands.Run(ctx, domain.DoorCommand{
		CallID: scope.CallID, Argv: x.Argv, Dir: filepath.Join(rn.cfg.SessionRoot, x.Dir), Stdin: x.Stdin,
		Timeout: x.Timeout, MaxOutputBytes: x.MaxOutputBytes, HardenGit: decision.HardenGit,
	})
	if failure, ok := errors.AsType[*domain.DoorError](err); ok {
		return refuse(failure.Code, failure.Message, string(decision.Source))
	}
	if err != nil {
		return domain.DoorExecResult{}, fmt.Errorf("running %s's command %s: %w", x.Entry, line, err)
	}
	use.Decision, use.Duration = string(decision.Source), ran.Duration
	switch {
	case ran.Cancelled:
		use.Error, use.Message = domain.DoorCancelled, "cancelled"
	case ran.TimedOut:
		use.Error, use.Message = domain.DoorTimedOut, "timed out after "+domain.Seconds(x.Timeout)
	default:
		use.Ran, use.ExitCode = true, ran.ExitCode
	}
	if err := k.Record(ctx, scope, use); err != nil {
		return domain.DoorExecResult{}, err
	}
	if !use.Ran {
		return domain.DoorExecResult{Duration: ran.Duration, Refused: &domain.DoorError{Code: use.Error, Message: use.Message}}, nil
	}
	keys := rn.cfg.HiddenKeys
	return domain.DoorExecResult{
		ExitCode: ran.ExitCode, Duration: ran.Duration,
		Stdout: domain.ExtensionText(ran.Stdout.Head+ran.Stdout.Tail, keys), StdoutOmitted: ran.Stdout.Omitted(),
		Stderr: domain.ExtensionText(ran.Stderr.Head+ran.Stderr.Tail, keys), StderrOmitted: ran.Stderr.Omitted(),
	}, nil
}

func refusalText(d permission.Decision) string {
	if d.Source == permission.SourceDenyRule {
		return "the user's rule " + d.Detail + " in permissions.deny refused it"
	}
	if d.Detail != "" {
		return d.Detail
	}
	if d.Source == permission.SourceUser {
		return "you said no"
	}
	return d.Reason
}

func (k *doorKeeper) Record(_ context.Context, scope domain.DoorScope, use domain.DoorUse) error {
	rn := k.rn
	var env []domain.EnvValue
	if i := slices.IndexFunc(rn.cfg.Extensions, func(e domain.ActiveExtension) bool { return e.Name == use.Entry }); i >= 0 {
		env = rn.cfg.Extensions[i].Env
	}
	use.Kind, use.CallID = scope.Kind, scope.CallID
	rec := use.ForRecord(env, rn.cfg.HiddenKeys)
	if err := rn.record(session.Entry{Type: session.RecordExtensionIO, CallID: scope.CallID, Door: doorRecord(rec)}); err != nil {
		return err
	}
	if err := rn.emit(domain.Event{Kind: domain.EventExtensionIO, CallID: scope.CallID, DoorUse: rec}); err != nil {
		return &outputFailure{err}
	}
	return k.show(scope, rec)
}

func doorRecord(u domain.DoorUse) session.DoorRecord {
	return session.DoorRecord{
		Entry: u.Entry, Kind: u.Kind, Door: string(u.Door), Error: u.Error, Message: u.Message, Argv: u.Argv, Dir: u.Dir,
		ExitCode: u.ExitCode, Ran: u.Ran, Decision: u.Decision, Method: u.Method, URL: u.URL, Status: u.Status,
		SentBytes: u.SentBytes, ReceivedBytes: u.ReceivedBytes, Remote: u.Remote, DurationMS: u.Duration.Milliseconds(),
	}
}

func (k *doorKeeper) request(scope domain.DoorScope, entry string) *doorRequest {
	key := requestKey(scope, entry)
	r, ok := k.requests[key]
	if !ok {
		r = &doorRequest{}
		k.requests[key] = r
	}
	return r
}

func (k *doorKeeper) show(scope domain.DoorScope, u domain.DoorUse) error {
	k.mu.Lock()
	r := k.request(scope, u.Entry)
	text := domain.ExtensionShown(u.Line())
	if u.Refused() {
		i := slices.IndexFunc(r.refusals, func(f doorRefusal) bool { return f.text == text })
		if i < 0 {
			r.refusals = append(r.refusals, doorRefusal{text: text})
			i = len(r.refusals) - 1
		}
		r.refusals[i].count++
		k.mu.Unlock()
		return nil
	}
	if r.shown == domain.MaxDoorTranscriptLines {
		r.more++
		k.mu.Unlock()
		return nil
	}
	r.shown++
	k.mu.Unlock()
	return k.emit(domain.DoorLine{Entry: u.Entry, Text: text})
}

func (k *doorKeeper) emit(line domain.DoorLine) error {
	if err := k.rn.emit(domain.Event{Kind: domain.EventDoorLine, Door: line}); err != nil {
		return &outputFailure{err}
	}
	return nil
}

func (rn *run) doorsEnded(scope domain.DoorScope, entry string) error {
	if rn.doors == nil {
		return nil
	}
	k := rn.doors
	k.mu.Lock()
	key := requestKey(scope, entry)
	r, ok := k.requests[key]
	delete(k.requests, key)
	k.mu.Unlock()
	if !ok {
		return nil
	}
	for _, f := range r.refusals {
		if r.shown == domain.MaxDoorTranscriptLines {
			r.more += f.count
			continue
		}
		r.shown++
		text := f.text
		if f.count > 1 {
			text += fmt.Sprintf(" ×%d", f.count)
		}
		if err := k.emit(domain.DoorLine{Entry: entry, Text: text, Refused: true}); err != nil {
			return err
		}
	}
	if r.more == 0 {
		return nil
	}
	noun := "operations"
	if r.more == 1 {
		noun = "operation"
	}
	return k.emit(domain.DoorLine{Entry: entry, Text: fmt.Sprintf("%s: %d more %s in this request (see the journal)", entry, r.more, noun)})
}
