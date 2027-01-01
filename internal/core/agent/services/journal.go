package services

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var resultStatuses = map[domain.OutcomeStatus]session.ResultStatus{
	domain.StatusCompleted: session.ResultCompleted,
	domain.StatusRejected:  session.ResultRejected,
	domain.StatusFailed:    session.ResultFailed,
	domain.StatusTimedOut:  session.ResultTimedOut,
	domain.StatusCancelled: session.ResultCancelled,
	domain.StatusNotRun:    session.ResultNotRun,
}

func resultStatus(o domain.Outcome) session.ResultStatus {
	if o.MayHaveRun {
		return session.ResultOutcomeUnknown
	}
	return resultStatuses[o.Status]
}

func newRunID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (r *Runner) unsaved(err error) error {
	if errors.Is(err, session.ErrJournalStopped) {
		r.journalStopped.Store(true)
		err = fmt.Errorf("%w; %w to go on", err, r.cfg.resumes())
	}
	return &unsavedError{err: err}
}

type unsavedError struct{ err error }

func (e *unsavedError) Error() string { return "recording the session journal: " + e.err.Error() }

func (e *unsavedError) Unwrap() error { return e.err }

func (rn *run) record(e session.Entry) error {
	_, err := rn.recordSeq(e)
	return err
}

func (rn *run) recordSeq(e session.Entry) (int64, error) {
	if rn.deps.Journal == nil {
		return 0, nil
	}
	e.RunID = rn.id
	seq, err := rn.deps.Journal.Append(e)
	if err != nil {
		return 0, rn.unsaved(err)
	}
	return seq, nil
}

func (rn *run) recordSync(e session.Entry) error {
	if rn.deps.Journal == nil {
		return nil
	}
	e.RunID = rn.id
	if err := rn.deps.Journal.AppendSync(e); err != nil {
		return rn.unsaved(err)
	}
	return nil
}

type toolJournal struct {
	inner      sessionports.Journal
	parentCall string
	agent      string
}

func (j *toolJournal) Append(e session.Entry) (int64, error) {
	if e.Type == session.RecordRequestFailed {
		return j.inner.Append(e)
	}
	if !e.Type.NestedCallRecord() {
		return 0, nil
	}
	e.ParentCallID, e.Agent = j.parentCall, j.agent
	return j.inner.Append(e)
}

func (j *toolJournal) AppendSync(e session.Entry) error {
	if !e.Type.NestedCallRecord() {
		return nil
	}
	e.ParentCallID, e.Agent = j.parentCall, j.agent
	return j.inner.AppendSync(e)
}

func (*toolJournal) Close() error {
	return nil
}

func journalEnd(err error) domain.RunEnd {
	return domain.RunEnd{Reason: domain.EndError, Message: err.Error(), Own: conversation.OwnWords(err), Unsaved: err.Error()}
}

func (c Config) resumes() error {
	return conversation.OwnText("exit and run " + c.ResumeCommand)
}

func alsoUnsaved(end domain.RunEnd, err error) domain.RunEnd {
	if _, ok := errors.AsType[*unsavedError](err); ok {
		if end.Unsaved != "" {
			return end
		}
		end.Unsaved = err.Error()
	}
	if end.Message == end.Reason.String() {
		end.Message = err.Error()
	} else {
		end.Message += "; " + err.Error()
	}
	end.Own = append(end.Own, conversation.OwnWords(err)...)
	return end
}

func (rn *run) recordFailedRequest(perr *conversation.ProviderError) error {
	if perr.Kind == conversation.ErrorCancelled || rn.ctx.Err() != nil {
		return nil
	}
	return rn.record(session.Entry{Type: session.RecordRequestFailed, Failed: session.FailedRequest{
		RequestID: perr.RequestID,
		Kind:      perr.Kind.String(),
		Status:    perr.Status,
		Message:   perr.Message,
	}})
}

func (rn *run) recordResult(callID string, out domain.Outcome) error {
	e := session.Entry{CallID: callID, Result: resultRecord(out)}
	switch out.Status {
	case domain.StatusRejected:
		e.Type = session.RecordToolRejected
	case domain.StatusNotRun:
		e.Type = session.RecordNotRun
	default:
		e.Type = session.RecordToolCompleted
	}
	return rn.record(e)
}

func (rn *run) recordLaunch(callID string) func(execution.Launch) error {
	return func(l execution.Launch) error {
		if l.ShellID != "" {
			rn.nameBackground(rn.id, callID, l.ShellID)
		}
		return rn.recordSync(session.Entry{
			Type:   session.RecordToolLaunched,
			CallID: callID,
			Launch: session.Launch{PGID: l.PGID, StartTime: l.StartTime},
		})
	}
}

func (rn *run) recordWriting(callID string) func(domain.EditHashes) error {
	return func(h domain.EditHashes) error {
		return rn.recordSync(session.Entry{
			Type:   session.RecordEditWriting,
			CallID: callID,
			Hashes: session.EditHashes{Before: h.Before, After: h.After},
		})
	}
}

func resultRecord(o domain.Outcome) session.Result {
	return session.Result{
		Status:       resultStatus(o),
		NotRun:       string(o.NotRun),
		ExitCode:     o.ExitCode,
		HasExitCode:  o.HasExitCode,
		Truncated:    o.Truncated,
		Content:      o.Content,
		IsError:      o.IsError,
		Images:       o.Images,
		Instructions: session.InstructionsSent{Folders: o.Instructions.Folders, Files: recordedFiles(o.Instructions.Files), Block: o.Instructions.Block},
		Report:       recordedReport(o.Report),
		Started:      o.Started,
	}
}

func recordedReport(h *domain.HandoffReport) *session.BuildReport {
	if h == nil {
		return nil
	}
	r := &session.BuildReport{Outcome: h.Outcome(), Received: h.Report != nil, SentBack: h.SentBack, Unchanged: h.Unchanged, ChangedCount: h.ChangedCount, EditedOutside: h.EditedOutside, CallsAfterReport: h.CallsAfterReport}
	for _, f := range h.ChangedFiles {
		r.ChangedFiles = append(r.ChangedFiles, session.ChangedFile{Path: f.Path, Change: session.FileChange(f.How)})
	}
	if h.Report == nil {
		for _, t := range h.Tasks {
			r.Missing = append(r.Missing, t.ID)
		}
		return r
	}
	for _, t := range h.Report.Tasks {
		r.Tasks = append(r.Tasks, session.ReportedTask{ID: t.ID, Status: string(t.Status), Evidence: t.Evidence})
	}
	r.Missing, r.Unknown, r.Repeated, r.NoEvidence = h.Gaps.Missing, h.Gaps.Unknown, h.Gaps.Repeated, h.Gaps.NoEvidence
	r.Decisions, r.Found, r.OutsideChanges = h.Report.Decisions, h.Report.Found, h.Report.OutsideChanges
	return r
}

func recordedFiles(files []domain.InstructionFile) []session.InstructionFile {
	var recorded []session.InstructionFile
	for _, f := range files {
		recorded = append(recorded, session.InstructionFile{Path: f.Path, Bytes: f.Bytes})
	}
	return recorded
}

var locationNames = map[permission.Location]string{
	permission.LocationInside:    "inside",
	permission.LocationOutside:   "outside",
	permission.LocationProtected: "protected",
}

func actionRecord(a permission.Action) session.Action {
	switch a.Kind {
	case permission.ActionCommand:
		return session.Action{Kind: session.ActionCommand, Tool: a.Tool, Command: a.Command, Background: a.Background}
	case permission.ActionShell:
		return session.Action{Kind: session.ActionShell, Tool: a.Tool, Operation: a.Shell.Operation, ShellID: a.Shell.ID, WaitSeconds: a.Shell.WaitSeconds()}
	case permission.ActionEdit:
		return session.Action{
			Kind:     session.ActionEdit,
			Tool:     a.Tool,
			Path:     a.Edit.Path,
			Location: locationNames[a.Edit.Location],
			Create:   a.Edit.Create,
			OldText:  a.Edit.OldText,
			NewText:  a.Edit.NewText,
		}
	case permission.ActionSkill:
		return session.Action{Kind: session.ActionSkill, Tool: a.Tool, Skill: a.Skill.Name, File: a.Skill.File}
	case permission.ActionMCP:
		return session.Action{Kind: session.ActionMCP, Tool: a.Tool, Server: a.MCP.Server, Name: a.MCP.Tool, Args: a.MCP.Arguments}
	case permission.ActionExtension:
		return session.Action{Kind: session.ActionExtension, Tool: a.Tool, Server: a.Extension.Entry, Name: a.Extension.Tool, Args: a.Extension.Input}
	case permission.ActionRead:
		r := a.Read
		return session.Action{Kind: session.ActionRead, Tool: a.Tool, Path: r.Path, Location: locationNames[r.Location], Offset: r.Offset, Limit: r.Limit}
	case permission.ActionExplore:
		return session.Action{Kind: session.ActionExplore, Tool: a.Tool, Question: a.Question, Helper: a.Helper, Operation: helperOps[a.HelperOp]}
	case permission.ActionQuestion:
		choices := make([]session.QuestionChoice, 0, len(a.Choices.List()))
		for _, c := range a.Choices.List() {
			choices = append(choices, session.QuestionChoice{Text: c.Text, Detail: c.Detail})
		}
		return session.Action{Kind: session.ActionQuestion, Tool: a.Tool, Question: a.Question, Choices: choices}
	case permission.ActionNotes:
		return session.Action{Kind: session.ActionNotes, Tool: a.Tool}
	case permission.ActionBuild:
		tasks := make([]session.HandoffTask, 0, len(a.Handoff.List()))
		for _, t := range a.Handoff.List() {
			tasks = append(tasks, session.HandoffTask{ID: t.ID, Task: t.Task, DoneWhen: t.DoneWhen})
		}
		return session.Action{Kind: session.ActionBuild, Tool: a.Tool, Question: a.Task, Tasks: tasks, Fresh: a.Fresh}
	case permission.ActionBuildMessage:
		return session.Action{Kind: session.ActionBuildMessage, Tool: a.Tool, Question: a.Task}
	case permission.ActionBuildDiff:
		return session.Action{Kind: session.ActionBuildDiff, Tool: a.Tool, Path: a.DiffPath}
	case permission.ActionBuildReport:
		return session.Action{Kind: session.ActionBuildReport, Tool: a.Tool}
	case permission.ActionToolbox:
		t := a.Toolbox
		return session.Action{Kind: session.ActionToolbox, Tool: a.Tool, Operation: t.Operation, Pattern: t.Query, Server: t.Group, Name: t.Tool, Offset: t.Page}
	case permission.ActionSearch:
		return session.Action{Kind: session.ActionSearch, Tool: a.Tool, Path: a.Read.Path, Location: locationNames[a.Read.Location], Pattern: a.Search.Pattern, Name: a.Search.Name}
	}
	return session.Action{Tool: a.Tool, Command: a.Command}
}

var helperOps = map[permission.HelperOp]string{
	permission.HelperFollowUp: session.HelperFollowUp,
	permission.HelperClose:    session.HelperClose,
}

func (r *Runner) discardedRecord(resp conversation.Response, reason session.DiscardReason) session.Entry {
	e := keptRecord(domain.HideKeysInReply(resp, r.cfg.HiddenKeys()))
	e.Assistant.Kept, e.Assistant.Discard = false, reason
	return e
}

func keptRecord(resp conversation.Response) session.Entry {
	return session.Entry{
		Type: session.RecordAssistantMessage,
		Assistant: session.Assistant{
			Message: resp.Message,
			Stop:    resp.Stop,
			Usage:   resp.Usage,
			Kept:    true,
			Web:     resp.Web,
		},
	}
}

func endRecord(end domain.RunEnd) session.Entry {
	t := session.RecordRunFailed
	switch end.Reason {
	case domain.EndFinished, domain.EndLimit:
		t = session.RecordRunCompleted
	case domain.EndCancelled:
		t = session.RecordRunCancelled
	}
	return session.Entry{Type: t, End: session.RunEnd{
		Reason:   end.Reason.String(),
		Limit:    string(end.Limit),
		ExitCode: end.ExitCode,
		Message:  end.Message,
	}}
}

func (r *Runner) root() *Runner {
	for r.parent != nil {
		r = r.parent
	}
	return r
}

func (r *Runner) noteUnsure(a permission.Action, out domain.Outcome) {
	rec := actionRecord(a)
	if !session.MayHaveRun(rec, resultStatus(out)) {
		return
	}
	root := r.root()
	root.mu.Lock()
	defer root.mu.Unlock()
	root.unsure = append(root.unsure, rec)
}

func (rn *run) repeatsUnknown(a permission.Action) bool {
	rec := actionRecord(a)
	root := rn.root()
	root.mu.Lock()
	defer root.mu.Unlock()
	return slices.ContainsFunc(root.unsure, func(u session.Action) bool { return session.SameAction(u, rec) })
}
