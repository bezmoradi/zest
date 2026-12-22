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

func (rn *run) filtersFor(tool string) []domain.ActiveExtension {
	if rn.cfg.NoFilters || rn.deps.Filters == nil {
		return nil
	}
	var out []domain.ActiveExtension
	for _, e := range rn.cfg.Extensions {
		if e.Filters(tool) {
			out = append(out, e)
		}
	}
	return out
}

func captureFor(filters []domain.ActiveExtension) int {
	largest := 0
	for _, f := range filters {
		largest = max(largest, min(max(f.MaxInputBytes, domain.MinExtensionInputBytes), domain.ExtensionInputCeiling))
	}
	return 2 * largest
}

func (rn *run) noteExtensionRun(run domain.ExtensionRun) error {
	if err := rn.recordExtensionRun(run); err != nil {
		return err
	}
	return rn.emitExtensionRun(run)
}

func (rn *run) recordExtensionRun(run domain.ExtensionRun) error {
	if err := rn.record(session.Entry{Type: session.RecordExtensionRun, CallID: run.CallID, Extension: extensionRecord(run)}); err != nil {
		return err
	}
	rn.trace("extension_run", "call_id", run.CallID, "extension", run.Entry, "kind", run.Kind, "status", run.Status, "reason", run.Reason, "duration_ms", run.Duration.Milliseconds())
	return nil
}

func (rn *run) emitWarnings(warned []domain.ExtensionRun, inPrompt bool) error {
	for _, run := range warned {
		run.InPrompt = inPrompt
		if err := rn.emitExtensionRun(run); err != nil {
			return err
		}
	}
	return nil
}

func warningLines(warned []domain.ExtensionRun) []string {
	lines := make([]string, 0, len(warned))
	for _, run := range warned {
		lines = append(lines, run.Line())
	}
	return lines
}

func (rn *run) emitExtensionRun(run domain.ExtensionRun) error {
	if err := rn.emit(domain.Event{Kind: domain.EventExtensionRun, CallID: run.CallID, Extension: run}); err != nil {
		return &outputFailure{err}
	}
	return nil
}

type outputFailure struct{ err error }

func (o *outputFailure) Error() string { return o.err.Error() }

func haltFor(err error) *halt {
	if out, ok := errors.AsType[*outputFailure](err); ok {
		return &halt{end: outputError(out.err), rest: domain.NotRunInterrupted}
	}
	return &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
}

func extensionRecord(r domain.ExtensionRun) session.ExtensionRecord {
	return session.ExtensionRecord{
		Entry: r.Entry, SHA256: r.SHA256, Kind: r.Kind, Status: r.Status, Reason: r.Reason, Detail: r.Detail,
		Message: r.Message, DurationMS: r.Duration.Milliseconds(), InBytes: r.InBytes, OutBytes: r.OutBytes, Original: r.Original,
	}
}

func (rn *run) failedRun(e domain.ActiveExtension, kind, callID string, err error) (domain.ExtensionRun, error) {
	run := domain.ExtensionRun{Entry: e.Name, SHA256: e.SHA256, Kind: kind, CallID: callID, Status: domain.RunFailed}
	failure, ok := errors.AsType[*domain.RunError](err)
	if !ok {
		return run, err
	}
	run.Reason, run.Detail = failure.Reason, rn.extensionShown(failure.Detail)
	return run, nil
}

func unavailable(e domain.ActiveExtension) error {
	return &domain.RunError{Reason: domain.ReasonNotStarted, Detail: "it didn't start: " + e.Unavailable}
}

func (rn *run) checkKind(prepared domain.PreparedCall, e domain.ActiveExtension) (domain.CheckInput, bool) {
	a := prepared.Action
	in := domain.CheckInput{Tool: prepared.Tool, CallID: prepared.CallID, Root: rn.cfg.SessionRoot}
	keys := rn.cfg.HiddenKeys
	switch {
	case a.Kind == permission.ActionCommand && e.Checks(prepared.Tool):
		in.Kind = domain.KindCommandCheck
		cmd := &domain.CommandCheck{Line: domain.ExtensionText(a.Command, keys), Background: a.Background, Autopilot: rn.Autopilot()}
		if prepared.Tool != bashTool {
			for _, arg := range prepared.Args {
				cmd.Args = append(cmd.Args, domain.ExtensionText(arg, keys))
			}
			if cmd.Args == nil {
				cmd.Args = []string{}
			}
		}
		in.Command = cmd
		return in, true
	case a.Kind == permission.ActionEdit && e.EditCheck:
		in.Kind = domain.KindEditCheck
		edit := &domain.EditCheck{
			Path: domain.ExtensionText(a.Edit.Path, keys), Location: editLocation(a.Edit.Location), Create: a.Edit.Create,
			OldText: domain.ExtensionText(a.Edit.OldText, keys), NewText: domain.ExtensionText(a.Edit.NewText, keys),
		}
		budget := min(e.MaxInputBytes, domain.ExtensionInputCeiling)
		if a.Edit.Diff != "" {
			diff := domain.CutStream(domain.WholeStream(a.Edit.Diff), keys, budget/2)
			edit.Diff = &diff
		}
		if a.Edit.Location == permission.LocationInside && prepared.Edit.Planned() {
			after := domain.CutStream(domain.WholeStream(string(prepared.Edit.Content)), keys, budget/2)
			edit.After = &after
		}
		in.Edit = edit
		return in, true
	}
	return in, false
}

const bashTool = "bash"

func editLocation(l permission.Location) string {
	switch l {
	case permission.LocationInside:
		return domain.LocationInside
	case permission.LocationProtected:
		return domain.LocationProtected
	}
	return domain.LocationOutside
}

func (rn *run) checkCall(call conversation.ToolCall, prepared domain.PreparedCall) (domain.Outcome, *halt, []domain.ExtensionRun, bool) {
	if rn.deps.Checks == nil {
		return domain.Outcome{}, nil, nil, false
	}
	var warned []domain.ExtensionRun
	for _, e := range rn.cfg.Extensions {
		in, ok := rn.checkKind(prepared, e)
		if !ok {
			continue
		}
		started := time.Now()
		var reply domain.CheckReply
		var err error
		if e.Unavailable != "" {
			err = unavailable(e)
		} else {
			if err := rn.snapshotBeforeExtension(e); err != nil {
				return notRun(domain.NotRunInterrupted), haltFor(err), nil, true
			}
			scope := rn.doorScope(call.ID, in.Kind, prepared.Tool)
			reply, err = rn.deps.Checks.Check(rn.ctx, scope, rn.doorKeeper(), e, in)
			if derr := rn.doorsEnded(scope, e.Name); derr != nil {
				return notRun(domain.NotRunInterrupted), haltFor(derr), nil, true
			}
		}
		run := domain.ExtensionRun{Entry: e.Name, SHA256: e.SHA256, Kind: in.Kind, CallID: call.ID, Duration: time.Since(started)}
		if err != nil {
			if run, err = rn.failedRun(e, in.Kind, call.ID, err); err != nil {
				end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("running the check %s on call %s: %v", e.Name, call.ID, err)}
				return notRun(domain.NotRunInterrupted), &halt{end: end, rest: domain.NotRunInterrupted}, nil, true
			}
			run.Duration = time.Since(started)
			if run.Reason == domain.ReasonCancelled && rn.ctx.Err() != nil {
				out, h := cancelledCall()
				return out, h, nil, true
			}
			text := fmt.Sprintf("Not run (denied): the check %s failed (%s: %s), so this call never ran.", e.Name, run.Reason, rn.deps.Sanitizer.Sanitize(run.Detail))
			out, h := rn.blockCall(call, prepared, run, warned, text)
			return out, h, nil, true
		}
		run.Message = rn.extensionShown(reply.Message)
		switch reply.Action {
		case domain.CheckWarn:
			run.Status = domain.RunWarned
		case domain.CheckBlock:
			run.Status = domain.RunBlocked
			text := fmt.Sprintf("Not run (denied): the extension %s blocked this call, so it never ran. Its reason: %s", e.Name, rn.deps.Sanitizer.Sanitize(run.Message))
			out, h := rn.blockCall(call, prepared, run, warned, text)
			return out, h, nil, true
		default:
			run.Status = domain.RunPassed
		}
		if run.Status == domain.RunWarned {
			if err := rn.recordExtensionRun(run); err != nil {
				return notRun(domain.NotRunInterrupted), haltFor(err), nil, true
			}
			warned = append(warned, run)
			continue
		}
		if err := rn.noteExtensionRun(run); err != nil {
			return notRun(domain.NotRunInterrupted), haltFor(err), nil, true
		}
	}
	return domain.Outcome{}, nil, warned, false
}

func (rn *run) blockCall(call conversation.ToolCall, prepared domain.PreparedCall, run domain.ExtensionRun, warned []domain.ExtensionRun, text string) (domain.Outcome, *halt) {
	if err := rn.emitWarnings(warned, false); err != nil {
		return notRun(domain.NotRunInterrupted), haltFor(err)
	}
	if err := rn.noteExtensionRun(run); err != nil {
		return notRun(domain.NotRunInterrupted), haltFor(err)
	}
	detail := run.Entry + ": " + run.Message
	if run.Status == domain.RunFailed {
		detail = run.Entry + " failed: " + run.Reason
	}
	decision := permission.Decision{Allowed: false, Source: permission.SourceExtension, Detail: detail}
	resolved := session.Entry{Type: session.RecordApprovalResolved, CallID: call.ID, Approval: session.Approval{Allowed: false, Source: string(decision.Source), Detail: decision.Detail}}
	if err := rn.record(resolved); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: journalEnd(err), rest: domain.NotRunInterrupted}
	}
	if err := rn.emit(domain.Event{Kind: domain.EventDecision, CallID: call.ID, Action: prepared.Action, Decision: decision}); err != nil {
		return notRun(domain.NotRunInterrupted), &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	return domain.Outcome{Status: domain.StatusNotRun, NotRun: domain.NotRunDenied, Content: text, IsError: true}, nil
}

func (rn *run) filterOutcome(a *admittedCall, r toolRun, ran error, out *domain.Outcome) *halt {
	path, _, saveErr := r.saved.finish()
	if ran != nil || out.Raw == nil {
		if ran != nil && out.Status != domain.StatusNotRun {
			*out = domain.Outcome{Status: out.Status, Content: domain.FilterSkipped, IsError: true}
		}
		if saveErr == nil {
			return nil
		}
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.SavedOutputWarning(a.id, saveErr)}); err != nil {
			return &halt{end: outputError(err), rest: domain.NotRunInterrupted}
		}
		return nil
	}
	raw := *out.Raw
	if saveErr == nil && path == "" {
		path, saveErr = rn.saveOriginal(a.id, domain.HideKeys(raw.Original(), rn.cfg.HiddenKeys))
	}
	if saveErr != nil {
		run := domain.ExtensionRun{Entry: r.filters[0].Name, SHA256: r.filters[0].SHA256, Kind: domain.KindOutputFilter, CallID: a.id, Status: domain.RunFailed,
			Reason: domain.ReasonOriginalNotSaved, Detail: domain.HideKeys("the original couldn't be saved: "+saveErr.Error(), rn.cfg.HiddenKeys)}
		return rn.withhold(out, run)
	}
	current := raw
	var names []string
	for _, f := range r.filters {
		started := time.Now()
		var reply domain.FilterReply
		var err error
		if f.Unavailable != "" {
			err = unavailable(f)
		} else {
			if err := rn.snapshotBeforeExtension(f); err != nil {
				return haltFor(err)
			}
			in := domain.FilterInput{Tool: a.prepared.Tool, CallID: a.id, Root: rn.cfg.SessionRoot, Raw: current.ForExtension(rn.cfg.HiddenKeys, f.MaxInputBytes)}
			scope := rn.doorScope(a.id, domain.KindOutputFilter, a.prepared.Tool)
			reply, err = rn.deps.Filters.Filter(rn.ctx, scope, rn.doorKeeper(), f, in)
			if derr := rn.doorsEnded(scope, f.Name); derr != nil {
				return haltFor(derr)
			}
		}
		run := domain.ExtensionRun{Entry: f.Name, SHA256: f.SHA256, Kind: domain.KindOutputFilter, CallID: a.id, Duration: time.Since(started), InBytes: current.TotalBytes(), Original: path, Chained: len(names) > 0}
		if err != nil {
			if run, err = rn.failedRun(f, domain.KindOutputFilter, a.id, err); err != nil {
				return &halt{end: domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("running the filter %s on call %s: %v", f.Name, a.id, err)}, rest: domain.NotRunInterrupted}
			}
			run.Duration, run.InBytes, run.Original, run.Chained = time.Since(started), current.TotalBytes(), path, len(names) > 0
			return rn.withhold(out, run)
		}
		run.Status = domain.RunKept
		if reply.Replace {
			run.Status = domain.RunReplaced
			current = replaced(current, reply)
			names = append(names, f.Name)
		}
		run.OutBytes = current.TotalBytes()
		if err := rn.noteExtensionRun(run); err != nil {
			return haltFor(err)
		}
	}
	out.Raw = nil
	if len(names) == 0 {
		return nil
	}
	out.Content, out.OutputLines = rn.renderFiltered(current, names, raw.TotalBytes()), 0
	return nil
}

func replaced(r domain.RawResult, reply domain.FilterReply) domain.RawResult {
	switch {
	case r.Command != nil:
		c := *r.Command
		c.Stdout, c.Stderr = domain.WholeStream(reply.Stdout), domain.WholeStream(reply.Stderr)
		r.Command = &c
	default:
		r = r.WithText(reply.Text)
	}
	return r
}

func (rn *run) renderFiltered(r domain.RawResult, names []string, from int64) string {
	var b strings.Builder
	b.WriteString(r.Lead)
	switch {
	case r.Command != nil:
		rn.writeFilteredStream(&b, "stdout", r.Command.Stdout.Head)
		rn.writeFilteredStream(&b, "stderr", r.Command.Stderr.Head)
	default:
		b.WriteString(rn.deps.Sanitizer.Sanitize(r.Text()))
		if !strings.HasSuffix(b.String(), "\n") {
			b.WriteString("\n")
		}
	}
	if r.Trail != "" {
		b.WriteString(r.Trail)
		if !strings.HasSuffix(r.Trail, "\n") {
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "Filtered by the extension %s (%s → %s).", strings.Join(names, ", "), conversation.GroupDigits(from), domain.ByteCount(int(r.TotalBytes())))
	return b.String()
}

func (rn *run) writeFilteredStream(b *strings.Builder, label, text string) {
	if text == "" {
		fmt.Fprintf(b, "%s: empty\n", label)
		return
	}
	fmt.Fprintf(b, "%s:\n", label)
	b.WriteString(rn.deps.Sanitizer.Sanitize(text))
	if !strings.HasSuffix(text, "\n") {
		b.WriteString("\n")
	}
}

func (rn *run) withhold(out *domain.Outcome, run domain.ExtensionRun) *halt {
	if err := rn.noteExtensionRun(run); err != nil {
		return haltFor(err)
	}
	*out = domain.Outcome{
		Status:    domain.StatusFailed,
		Content:   fmt.Sprintf("Withheld: the call ran, but the filter %s failed (%s: %s), so its result isn't shown. Don't run it again to see the result.", run.Entry, run.Reason, rn.deps.Sanitizer.Sanitize(run.Detail)),
		IsError:   true,
		SinceEdit: out.SinceEdit,
	}
	return nil
}

func (rn *run) saveOriginal(callID, content string) (string, error) {
	w, path, err := rn.deps.Outputs.CreateOriginal(rn.cfg.SessionID, callID)
	if err != nil {
		return "", err
	}
	if _, err := w.Write([]byte(content)); err != nil {
		return "", errors.Join(err, w.Close())
	}
	return path, w.Close()
}

func (rn *run) extensionShown(text string) string {
	return domain.ExtensionShown(rn.hideAsShown(text))
}

func (rn *run) hideAsShown(text string) string {
	return domain.HideAsShown(text, func(text string) string { return domain.HideKeys(text, rn.cfg.HiddenKeys) }, rn.deps.Sanitizer.Sanitize)
}
