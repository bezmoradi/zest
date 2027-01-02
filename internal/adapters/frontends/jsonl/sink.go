package jsonl

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Config struct {
	Stdout    io.Writer
	Stderr    io.Writer
	Sanitizer contracts.Sanitizer
}

type Sink struct {
	cfg       Config
	stdoutErr error
	reviewed  domain.PanelProgress
}

var _ ports.EventSink = (*Sink)(nil)

var statuses = map[domain.OutcomeStatus]string{
	domain.StatusCompleted: "completed",
	domain.StatusRejected:  "rejected",
	domain.StatusFailed:    "failed",
	domain.StatusTimedOut:  "timed_out",
	domain.StatusCancelled: "cancelled",
	domain.StatusNotRun:    "not_run",
}

var endReasons = map[domain.EndReason]string{
	domain.EndFinished:            "finished",
	domain.EndLimit:               "limit",
	domain.EndOutputLimit:         "output_limit",
	domain.EndRefused:             "refused",
	domain.EndContextLimit:        "context_limit",
	domain.EndResponseInterrupted: "response_interrupted",
	domain.EndUnexpectedStop:      "unexpected_stop",
	domain.EndError:               "error",
	domain.EndCancelled:           "cancelled",
	domain.EndCompactionFailed:    "compaction_failed",
}

func New(cfg Config) *Sink {
	return &Sink{cfg: cfg}
}

func (s *Sink) Emit(ev domain.Event) error {
	if ev.ParentCallID != "" {
		switch ev.Kind {
		case domain.EventAssistantText, domain.EventActionRequested, domain.EventDecision, domain.EventActionResult, domain.EventUsage, domain.EventHookRun, domain.EventExtensionRun, domain.EventExtensionIO, domain.EventNotice, domain.EventWaiting:
		default:
			return nil
		}
	}
	switch ev.Kind {
	case domain.EventSessionStarted:
		return s.write(s.session(ev.Session))
	case domain.EventUserMessage:
		return s.write(textRecord{header: head("user_message"), Text: s.clean(ev.Text)})
	case domain.EventAssistantText:
		return s.write(textRecord{header: s.head("assistant_text", ev), Text: s.clean(ev.Text)})
	case domain.EventActionRequested:
		return s.actionRequested(ev)
	case domain.EventDecision:
		return s.write(decisionRecord{
			header:   s.head("decision", ev),
			ActionID: s.exact(ev.CallID),
			Allowed:  ev.Decision.Allowed,
			Source:   s.clean(string(ev.Decision.Source)),
			Detail:   s.clean(ev.Decision.Detail),
			Reason:   s.clean(ev.Decision.Reason),
		})
	case domain.EventActionResult:
		return s.actionResult(ev)
	case domain.EventUsage:
		return s.write(s.usage(ev))
	case domain.EventRunEnd:
		return s.runEnd(ev.End)
	case domain.EventHookRun:
		return s.hookRun(ev)
	case domain.EventExtensionRun:
		return s.extensionRun(ev)
	case domain.EventExtensionIO:
		return s.extensionIO(ev)
	case domain.EventOutputLimitContinue:
		return s.write(outputLimitContinueRecord{header: head("output_limit_continue"), Try: ev.Continue.Try, MaxTries: domain.MaxOutputLimitContinues})
	case domain.EventRecovery:
		return s.recovery(ev.Recovery)
	case domain.EventWeb:
		return s.web(ev)
	case domain.EventPanel:
		return s.review(ev.Panel)
	case domain.EventNotice:
		return s.notice(s.clean(ev.Text))
	case domain.EventWaiting:
		return s.notice(domain.WaitNotice(ev.Wait.Cause, ev.Wait.For))
	case domain.EventHelpersWaiting:
		return s.notice(domain.HelpersWaitingNotice(ev.HelpersLeft))
	}
	return nil
}

func (s *Sink) notice(text string) error {
	if _, err := io.WriteString(s.cfg.Stderr, "zest: "+text+"\n"); err != nil {
		return fmt.Errorf("writing a notice to stderr: %w", err)
	}
	return nil
}

func head(recordType string) header {
	return header{SchemaVersion: schemaVersion, Type: recordType}
}

func (s *Sink) head(recordType string, ev domain.Event) header {
	h := head(recordType)
	h.ParentActionID = s.exact(ev.ParentCallID)
	return h
}

func (s *Sink) session(info domain.SessionInfo) sessionRecord {
	return sessionRecord{
		header:       head("session"),
		SessionID:    s.exact(info.ID),
		Model:        s.exact(info.Model),
		Provider:     s.exact(info.Provider),
		Root:         s.exact(info.Root),
		ZestVersion:  s.exact(info.ZestVersion),
		ShellPath:    s.exact(info.ShellPath),
		ShellVersion: s.clean(info.ShellVersion),
		ReadOnly:     info.ReadOnly,
	}
}

var locations = map[permission.Location]string{
	permission.LocationInside:    "inside",
	permission.LocationOutside:   "outside",
	permission.LocationProtected: "protected",
}

func (s *Sink) actionRequested(ev domain.Event) error {
	rec := actionRequestedRecord{
		header:   s.head("action_requested", ev),
		ActionID: s.exact(ev.CallID),
		Tool:     s.exact(ev.Action.Tool),
	}
	switch ev.Action.Kind {
	case permission.ActionCommand:
		rec.Action = action{Kind: "command", Command: s.exact(ev.Action.Command), Background: ev.Action.Background}
	case permission.ActionShell:
		rec.Action = shellAction{Kind: "shell", Operation: ev.Action.Shell.Operation, ID: s.exact(ev.Action.Shell.ID), WaitSeconds: ev.Action.Shell.WaitSeconds()}
	case permission.ActionEdit:
		e := ev.Action.Edit
		location, ok := locations[e.Location]
		if !ok {
			return fmt.Errorf("jsonl: edit %s has unknown location %d", ev.CallID, e.Location)
		}
		rec.Action = editAction{
			Kind:     "edit",
			Path:     s.exact(e.Path),
			Location: location,
			Create:   e.Create,
			OldText:  s.exact(e.OldText),
			NewText:  s.exact(e.NewText),
			Diff:     s.exact(e.Diff),
		}
	case permission.ActionSkill:
		rec.Action = skillAction{Kind: "skill", Name: s.exact(ev.Action.Skill.Name), File: s.exact(ev.Action.Skill.File)}
	case permission.ActionMCP:
		m := ev.Action.MCP
		rec.Action = mcpAction{Kind: "mcp", Server: s.exact(m.Server), Name: s.exact(m.Tool), Arguments: s.exact(m.Arguments)}
	case permission.ActionExtension:
		x := ev.Action.Extension
		rec.Action = mcpAction{Kind: "extension", Server: s.exact(x.Entry), Name: s.exact(x.Tool), Arguments: s.exact(x.Input)}
	case permission.ActionRead:
		r := ev.Action.Read
		location, ok := locations[r.Location]
		if !ok {
			return fmt.Errorf("jsonl: read %s has unknown location %d", ev.CallID, r.Location)
		}
		rec.Action = readAction{Kind: "read", Path: s.exact(r.Path), Location: location, Offset: r.Offset, Limit: r.Limit}
	case permission.ActionExplore:
		rec.Action = exploreAction{Kind: "explore", Operation: helperOps[ev.Action.HelperOp], Helper: ev.Action.Helper, Question: s.exact(ev.Action.Question)}
	case permission.ActionNotes:
		rec.Action = notesAction{Kind: "notes", Text: s.exact(ev.Action.Notes)}
	case permission.ActionBuild:
		tasks := make([]buildTask, 0, len(ev.Action.Handoff.List()))
		for _, t := range ev.Action.Handoff.List() {
			tasks = append(tasks, buildTask{ID: s.exact(t.ID), Task: s.exact(t.Task), DoneWhen: s.exact(t.DoneWhen)})
		}
		rec.Action = buildAction{Kind: "build", Task: s.exact(ev.Action.Task), Tasks: tasks, Fresh: ev.Action.Fresh}
	case permission.ActionBuildReport:
		r := ev.Action.Report
		if r == nil {
			return fmt.Errorf("jsonl: build_report %s has no report", ev.CallID)
		}
		rec.Action = reportAction{Kind: "build_report", Tasks: s.reported(r.Tasks), Decisions: s.texts(r.Decisions), Found: s.texts(r.Found), OutsideChanges: s.texts(r.OutsideChanges)}
	case permission.ActionBuildMessage:
		rec.Action = buildMessageAction{Kind: "build_message", Text: s.exact(ev.Action.Task)}
	case permission.ActionBuildDiff:
		rec.Action = buildDiffAction{Kind: "build_diff", Path: s.exact(ev.Action.DiffPath)}
	case permission.ActionToolbox:
		t := ev.Action.Toolbox
		rec.Action = toolboxAction{Kind: "toolbox", Operation: t.Operation, Query: s.exact(t.Query), Server: s.exact(t.Group), Name: s.exact(t.Tool), Page: t.Page}
	case permission.ActionSearch:
		r := ev.Action.Read
		location, ok := locations[r.Location]
		if !ok {
			return fmt.Errorf("jsonl: search %s has unknown location %d", ev.CallID, r.Location)
		}
		q := ev.Action.Search
		rec.Action = searchAction{Kind: "search", Path: s.exact(r.Path), Location: location, Pattern: s.exact(q.Pattern), Name: s.exact(q.Name)}
	default:
		return fmt.Errorf("jsonl: action %s has unknown kind %d", ev.CallID, ev.Action.Kind)
	}
	return s.write(rec)
}

func (s *Sink) actionResult(ev domain.Event) error {
	o := ev.Outcome
	status, ok := statuses[o.Status]
	if !ok {
		return fmt.Errorf("jsonl: action %s has unknown status %d", ev.CallID, o.Status)
	}
	if o.MayHaveRun {
		status = "outcome_unknown"
	}
	rec := actionResultRecord{
		header:    s.head("action_result", ev),
		ActionID:  s.exact(ev.CallID),
		Status:    status,
		Truncated: o.Truncated,
		Output:    s.clean(o.Content),
	}
	if o.Status == domain.StatusNotRun {
		rec.NotRunReason = s.clean(string(o.NotRun))
	}
	if o.HasExitCode {
		code := o.ExitCode
		rec.ExitCode = &code
	}
	if h := o.Report; h != nil {
		rec.Report = s.buildReport(h)
	}
	return s.write(rec)
}

func (s *Sink) buildReport(h *domain.HandoffReport) *buildReport {
	out := &buildReport{Outcome: h.Outcome(), Received: h.Report != nil, SentBack: h.SentBack, Unchanged: h.Unchanged, ChangedCount: h.ChangedCount, CallsAfterReport: h.CallsAfterReport, Tasks: []reportedTask{}, Missing: []string{}, Unknown: s.texts(h.Gaps.Unknown),
		Repeated: s.texts(h.Gaps.Repeated), NoEvidence: s.texts(h.Gaps.NoEvidence), Decisions: []string{}, Found: []string{}, OutsideChanges: []string{}}
	for _, f := range h.ChangedFiles {
		out.ChangedFiles = append(out.ChangedFiles, changedFile{Path: s.exact(f.Path), Change: f.How})
	}
	if len(h.EditedOutside) > 0 {
		out.EditedOutside = s.texts(h.EditedOutside)
	}
	if h.Report == nil {
		for _, t := range h.Tasks {
			out.Missing = append(out.Missing, s.exact(t.ID))
		}
		return out
	}
	out.Tasks, out.Missing = s.reported(h.Report.Tasks), s.texts(h.Gaps.Missing)
	out.Decisions, out.Found, out.OutsideChanges = s.texts(h.Report.Decisions), s.texts(h.Report.Found), s.texts(h.Report.OutsideChanges)
	return out
}

func (s *Sink) reported(tasks []permission.TaskReport) []reportedTask {
	out := make([]reportedTask, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, reportedTask{ID: s.exact(t.ID), Status: string(t.Status), Evidence: s.exact(t.Evidence)})
	}
	return out
}

func (s *Sink) texts(in []string) []string {
	out := make([]string, 0, len(in))
	for _, t := range in {
		out = append(out, s.exact(t))
	}
	return out
}

var recoveryStatuses = map[domain.RecoveryStatus]string{
	domain.RecoveryCompleted:      "completed",
	domain.RecoveryNotRun:         "not_run",
	domain.RecoveryOutcomeUnknown: "outcome_unknown",
	domain.RecoveryStillRunning:   "still_running",
}

func (s *Sink) recovery(c domain.RecoveredCall) error {
	status, ok := recoveryStatuses[c.Status]
	if !ok {
		return fmt.Errorf("jsonl: recovered action %s has unknown status %d", c.CallID, c.Status)
	}
	h := head("recovery")
	h.ParentActionID = s.exact(c.ParentCallID)
	rec := recoveryRecord{
		header:       h,
		ActionID:     s.exact(c.CallID),
		Status:       status,
		NotRunReason: s.clean(c.NotRun),
	}
	if c.Status == domain.RecoveryStillRunning {
		pgid := c.PGID
		rec.ProcessGroup = &pgid
	}
	return s.write(rec)
}

func (s *Sink) usage(ev domain.Event) usageRecord {
	u := ev.Usage
	return usageRecord{
		header:             s.head("usage", ev),
		InputTokens:        u.InputTokens,
		OutputTokens:       u.OutputTokens,
		CacheReadTokens:    u.CacheReadTokens,
		CacheWrite5mTokens: u.CacheWrite5mTokens,
		CacheWrite1hTokens: u.CacheWrite1hTokens,
		CostUSD:            usd(u.CostMicroUSD),
		RunCostUSD:         usd(ev.RunCost.MicroUSD),
		RunCostAtLeast:     ev.RunCost.AtLeast(),
		Estimated:          u.Estimated,
		PriceAssumed:       u.PriceAssumed,
		CostUnknown:        u.CostUnknown,
		Compactions:        u.Compactions,
		Purpose:            ev.UsagePurpose,
	}
}

func (s *Sink) web(ev domain.Event) error {
	c := ev.Web
	rec := webRecord{header: head("web"), Kind: c.Kind.String(), Error: s.clean(c.Error), CostUSD: usd(c.CostMicroUSD)}
	if domain.IsWebSearch(c) {
		rec.Query = s.exact(c.Target)
	} else {
		rec.URL = s.exact(c.Target)
	}
	return s.write(rec)
}

func usd(micro int64) float64 {
	return float64(micro) / 1e6
}

func (s *Sink) runEnd(end domain.RunEnd) error {
	reason, ok := endReasons[end.Reason]
	if !ok {
		return fmt.Errorf("jsonl: unknown end reason %d", end.Reason)
	}
	if line := end.CheckFiles.Line(); line != "" {
		if _, err := io.WriteString(s.cfg.Stderr, "zest: "+s.clean(line)+"\n"); err != nil {
			return fmt.Errorf("writing a notice to stderr: %w", err)
		}
	}
	if s.stdoutErr != nil {
		return s.endOnStderr(reason, end.Message)
	}
	var changed []string
	for _, p := range end.CheckFiles.Files {
		changed = append(changed, s.exact(p))
	}
	err := s.write(runEndRecord{
		header:            head("run_end"),
		Reason:            reason,
		Limit:             s.clean(string(end.Limit)),
		ExitCode:          end.ExitCode,
		Message:           s.clean(end.Message),
		CheckFilesChanged: changed,
	})
	if err != nil && s.stdoutErr != nil {
		return errors.Join(err, s.endOnStderr(endReasons[domain.EndError], "writing output: "+err.Error()))
	}
	return err
}

func (s *Sink) endOnStderr(reason, message string) error {
	line := "zest: run ended: " + reason
	if message != "" {
		line += ": " + s.clean(message)
	}
	if _, err := io.WriteString(s.cfg.Stderr, line+"\n"); err != nil {
		return fmt.Errorf("writing a notice to stderr: %w", err)
	}
	return nil
}

func (s *Sink) write(record any) error {
	line, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("jsonl: encode record: %w", err)
	}
	if _, err := s.cfg.Stdout.Write(append(line, '\n')); err != nil {
		s.stdoutErr = err
		return fmt.Errorf("write a record to stdout: %w", err)
	}
	return nil
}

func (s *Sink) clean(text string) string {
	return s.cfg.Sanitizer.Sanitize(text)
}

func (s *Sink) exact(text string) string {
	return s.cfg.Sanitizer.Reveal(text)
}

var helperOps = map[permission.HelperOp]string{
	permission.HelperFollowUp: "follow_up",
	permission.HelperClose:    "close",
}
