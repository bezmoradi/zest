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
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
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
	dir, asker := filepath.Join(rn.cfg.SessionRoot, x.Dir), scope.Asker(x.Entry)
	action := permission.Action{Kind: permission.ActionCommand, Tool: bashTool, Command: line}
	if x.Dir != "." {
		action.Dir, asker = dir, asker+", to run in "+x.Dir
	}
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
	req := permission.ApprovalRequest{CallID: scope.CallID, Action: action, SessionRoot: rn.cfg.SessionRoot, Autopilot: rn.Autopilot(), Extension: asker}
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
	rn.worked.Store(true)
	ran, err := rn.deps.DoorCommands.Run(ctx, domain.DoorCommand{
		CallID: scope.CallID, Argv: x.Argv, Root: rn.cfg.SessionRoot, Dir: x.Dir, Stdin: x.Stdin,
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

func (k *doorKeeper) File(ctx context.Context, scope domain.DoorScope, f domain.DoorFile) (domain.DoorFileAnswer, error) {
	rn := k.rn
	req := permission.ApprovalRequest{
		CallID: scope.CallID, SessionRoot: rn.cfg.SessionRoot, Autopilot: rn.Autopilot(), Extension: scope.Asker(f.Entry),
		ModelDriven: scope.Kind == domain.KindTool, OverLimit: f.OverLimit,
	}
	reached := f.Reached
	if reached == f.Path {
		reached = ""
	}
	door := permission.DoorFilesRead
	if f.Write {
		door = permission.DoorFilesWrite
		req.Action = permission.Action{Kind: permission.ActionEdit, Tool: string(door), Edit: permission.EditChange{
			Path: f.Path, Target: reached, Change: f.Change,
			Location: permission.ExtensionWriteLocation([]string{rn.cfg.SessionRoot, f.RealRoot}, f.GitDirs, f.Path, f.Reached),
		}}
	} else {
		inside := permission.ExtensionInside([]string{rn.cfg.SessionRoot, f.RealRoot}, f.Path, f.Reached)
		req.Action = permission.Action{Kind: permission.ActionRead, Tool: string(door), Read: permission.FileRead{
			Path: f.Path, Shown: f.Path, Real: f.Reached, Linked: reached != "", Location: permission.ReadLocation(inside, f.Path, f.Reached),
		}}
	}
	decision, err := rn.deps.Approver.Decide(ctx, req)
	if err != nil {
		return domain.DoorFileAnswer{}, fmt.Errorf("deciding on %s's file %s: %w", f.Entry, f.Path, err)
	}
	asked := decision.Source != permission.SourceExtension || f.OverLimit != ""
	if decision.Allowed {
		if f.Write {
			rn.worked.Store(true)
		}
		return domain.DoorFileAnswer{Asked: asked}, nil
	}
	use := domain.DoorUse{Entry: f.Entry, Door: door, Path: f.Path, Error: domain.DoorDenied, Message: refusalText(decision), Decision: string(decision.Source)}
	if decision.Source == permission.SourceCancelled {
		use.Error = domain.DoorCancelled
	}
	refused := &domain.DoorError{Code: use.Error, Message: use.Message}
	return domain.DoorFileAnswer{Refused: refused, Asked: asked}, k.Record(ctx, scope, use)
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

const doorModelPurpose = "extension"

func (k *doorKeeper) Model(ctx context.Context, scope domain.DoorScope, m domain.DoorModel) (domain.DoorModelResult, error) {
	rn := k.rn
	rn.usageMu.Lock()
	over := rn.budget.OverCost()
	rn.usageMu.Unlock()
	if over {
		return domain.DoorModelResult{Refused: &domain.DoorError{Code: domain.DoorLimit, Message: "the run reached its spending limit (agent.max_run_cost_usd)"}}, nil
	}
	messages := make([]conversation.Message, 0, len(m.Messages))
	for _, msg := range m.Messages {
		role := conversation.RoleUser
		if msg.Role == domain.DoorModelAssistant {
			role = conversation.RoleAssistant
		}
		messages = append(messages, conversation.Message{Role: role, Blocks: []conversation.Block{{Kind: conversation.BlockText, Text: msg.Text}}})
	}
	var waitErr error
	req := conversation.Request{
		Model: rn.cfg.Model, System: m.System, Messages: messages, MaxOutputTokens: m.MaxTokens,
		Trace: conversation.TraceScope{SessionID: rn.cfg.SessionID, RunID: rn.id, ParentCallID: scope.CallID},
		OnWait: func(w conversation.Wait) {
			if waitErr == nil && domain.ShowsWait(w) {
				waitErr = rn.emitBesideHelpers(domain.Event{Kind: domain.EventWaiting, Wait: w})
			}
		},
	}
	resp, err := rn.callModel(doorModelPurpose, req, func() (conversation.Response, error) {
		return rn.deps.Provider.Stream(ctx, req, func(conversation.TextDelta) {})
	})
	usage := resp.Usage
	if perr, ok := errors.AsType[*conversation.ProviderError](err); ok {
		usage = perr.Usage
	}
	if usage != (conversation.Usage{}) {
		if cerr := k.countModel(usage); cerr != nil {
			return domain.DoorModelResult{}, cerr
		}
	}
	if waitErr != nil {
		return domain.DoorModelResult{}, &outputFailure{waitErr}
	}
	result := domain.DoorModelResult{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, CostMicroUSD: max(usage.CostMicroUSD, 0)}
	if err != nil {
		result.Refused = &domain.DoorError{Code: domain.DoorFailed, Message: err.Error()}
		return result, nil
	}
	result.Text, result.Stop = domain.ExtensionText(resp.Message.Text(), rn.cfg.HiddenKeys), domain.ModelStop(resp.Stop.Kind)
	return result, nil
}

func (k *doorKeeper) countModel(u conversation.Usage) error {
	rn := k.rn
	rn.usageMu.Lock()
	defer rn.usageMu.Unlock()
	if err := rn.recordUsage(u); err != nil {
		return err
	}
	if err := rn.countUsageFor(u, doorModelPurpose); err != nil {
		return &outputFailure{err}
	}
	return nil
}

func (k *doorKeeper) Ask(ctx context.Context, scope domain.DoorScope, q domain.DoorQuestion) (domain.DoorAnswer, error) {
	q.CallID = scope.CallID
	asker := k.rn.deps.Asker
	if asker == nil {
		return domain.DoorAnswer{Refused: &domain.DoorError{Code: domain.DoorNoUser, Message: "nobody can answer here"}}, nil
	}
	answer, err := asker.AskQuestion(ctx, q)
	switch {
	case errors.Is(err, domain.ErrNoUser):
		return domain.DoorAnswer{Refused: &domain.DoorError{Code: domain.DoorNoUser, Message: err.Error()}}, nil
	case errors.Is(err, domain.ErrQuestionCancelled) || ctx.Err() != nil:
		return domain.DoorAnswer{Refused: &domain.DoorError{Code: domain.DoorCancelled, Message: "the question was cancelled"}}, nil
	case err != nil:
		return domain.DoorAnswer{}, fmt.Errorf("asking %s's question: %w", q.Entry, err)
	case len(answer) > domain.MaxDoorAnswerBytes:
		return domain.DoorAnswer{Refused: &domain.DoorError{Code: domain.DoorTooLarge, Message: fmt.Sprintf("the answer is %d bytes, over %d", len(answer), domain.MaxDoorAnswerBytes)}}, nil
	}
	return domain.DoorAnswer{Answer: domain.ExtensionText(answer, k.rn.cfg.HiddenKeys)}, nil
}

func (k *doorKeeper) Record(_ context.Context, scope domain.DoorScope, use domain.DoorUse) error {
	rn := k.rn
	var env []domain.EnvValue
	if i := slices.IndexFunc(rn.cfg.Extensions, func(e domain.ActiveExtension) bool { return e.Name == use.Entry }); i >= 0 {
		env = rn.cfg.Extensions[i].Env
		if use.Grant == "" && !refusedUnstarted(use.Error) {
			use.Grant = onlyGrant(rn.cfg.Extensions[i].Doors, use.Door)
		}
	}
	use.Kind, use.CallID = scope.Kind, scope.CallID
	rec := use.ForRecord(env, rn.cfg.HiddenKeys)
	if err := rn.record(session.Entry{Type: session.RecordExtensionIO, CallID: scope.CallID, Door: doorRecord(rec)}); err != nil {
		return err
	}
	if err := rn.emit(domain.Event{Kind: domain.EventExtensionIO, CallID: scope.CallID, DoorUse: rec}); err != nil {
		return &outputFailure{err}
	}
	rn.trace("extension_io", doorTrace(rec)...)
	return k.show(scope, rec)
}

func refusedUnstarted(code string) bool {
	switch code {
	case domain.DoorDenied, domain.DoorReadOnly, domain.DoorBadRequest, domain.DoorLimit, domain.DoorTooLarge, domain.DoorNotInDescribe:
		return true
	}
	return false
}

func onlyGrant(doors []permission.Door, kind permission.DoorKind) string {
	grant := ""
	for _, d := range doors {
		if d.Kind != kind {
			continue
		}
		if grant != "" {
			return ""
		}
		grant = d.String()
	}
	return grant
}

func doorTrace(u domain.DoorUse) []any {
	fields := []any{
		"call_id", u.CallID, "extension", u.Entry, "kind", u.Kind, "door", string(u.Door), "grant", u.Grant,
		"error", u.Error, "duration_ms", u.Duration.Milliseconds(),
		"sent_bytes", u.SentBytes, "received_bytes", u.ReceivedBytes,
	}
	switch u.Door {
	case permission.DoorHTTP:
		fields = append(fields, "status", u.Status, "transport", domain.NetTCP, "url", u.URL, "remote", u.Remote)
	case permission.DoorNetConnect, permission.DoorNetListen:
		fields = append(fields, "op", u.Net.Op, "transport", u.Net.Protocol, "host", u.Net.Host, "port", u.Net.Port,
			"local", u.Net.Local, "remote", u.Remote, "tls_version", u.Net.TLSVersion)
	case permission.DoorExec:
		fields = append(fields, "argv", u.Argv)
		if u.Ran {
			fields = append(fields, "exit_code", u.ExitCode)
		}
	case permission.DoorUser:
		fields = append(fields, "op", u.User.Op)
	case permission.DoorModel:
		fields = append(fields, "input_tokens", u.Model.InputTokens, "output_tokens", u.Model.OutputTokens)
	}
	if paths := u.Files.Paths(); len(paths) > 0 {
		fields = append(fields, "paths", paths)
	}
	if u.Path != "" {
		fields = append(fields, "paths", []string{u.Path})
	}
	return fields
}

func doorRecord(u domain.DoorUse) session.DoorRecord {
	return session.DoorRecord{
		Entry: u.Entry, Kind: u.Kind, Door: string(u.Door), Error: u.Error, Message: u.Message, Argv: u.Argv, Dir: u.Dir,
		ExitCode: u.ExitCode, Ran: u.Ran, Decision: u.Decision, Method: u.Method, URL: u.URL, Status: u.Status,
		SentBytes: u.SentBytes, ReceivedBytes: u.ReceivedBytes, Remote: u.Remote, DurationMS: u.Duration.Milliseconds(),
		Path: u.Path, Files: fileRecord(u.Files), Net: session.DoorNet(u.Net), Model: session.DoorModel(u.Model),
		User: session.DoorUser(u.User),
	}
}

func fileRecord(f *domain.DoorFiles) *session.DoorFiles {
	if f == nil {
		return nil
	}
	return &session.DoorFiles{Read: f.Read, Created: f.Created, Changed: f.Changed, Renamed: f.Renamed, Deleted: f.Deleted, More: f.More}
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
	line := u.Line(scope.Root)
	if line == "" {
		k.mu.Unlock()
		return nil
	}
	text := k.rn.extensionShown(line)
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
	return k.emit(scope, domain.DoorLine{Entry: u.Entry, Text: text})
}

func (k *doorKeeper) emit(scope domain.DoorScope, line domain.DoorLine) error {
	if err := k.rn.emit(domain.Event{Kind: domain.EventDoorLine, CallID: scope.CallID, Door: line}); err != nil {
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
		if err := k.emit(scope, domain.DoorLine{Entry: entry, Text: text, Refused: true}); err != nil {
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
	return k.emit(scope, domain.DoorLine{Entry: entry, Text: fmt.Sprintf("%s: %d more %s in this request (see the journal)", entry, r.more, noun)})
}
