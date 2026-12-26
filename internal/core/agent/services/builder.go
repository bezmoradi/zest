package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var _ ports.BuilderSwitch = (*Runner)(nil)

const (
	buildReportKind = "build_report"

	snapshotBeforeBuild = "the project before the build"
	snapshotAfterBuild  = "the project after the build"
	snapshotAfterChecks = "the project after the checks"
	comparisonOfBuild   = "the files the build changed"

	maxRecordedFiles = 100
)

type builder struct {
	runner  *Runner
	sink    *builderSink
	journal *builderJournal
}

func (r *Runner) BuilderOn() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.builderOn
}

func (r *Runner) SetBuilder(_ context.Context, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return ErrBusy
	}
	if on == r.builderOn {
		return nil
	}
	r.builderOn = on
	return nil
}

func (r *Runner) recordPendingBuilder() error {
	if r.builderOn == r.recordedBuilder {
		return nil
	}
	if r.deps.Journal != nil {
		if _, err := r.deps.Journal.Append(session.Entry{Type: session.RecordBuilderChanged, Builder: r.builderOn}); err != nil {
			return r.unsaved(err)
		}
	}
	r.recordedBuilder = r.builderOn
	return nil
}

func (rn *run) build(ctx context.Context, callID string, a permission.Action) domain.BuildResult {
	b, start, err := rn.builderFor(callID, a.Fresh)
	if err != nil {
		return domain.BuildResult{End: domain.RunEnd{Reason: domain.EndError, Message: err.Error()}}
	}
	task := domain.BuilderHandoff(a.Task, a.Handoff.List())
	switch start {
	case startAfterContextLimit:
		task = domain.BuilderFreshTask(task)
	case startRestarted:
		task = domain.BuilderRestartTask(task)
	}
	fresh := start == startAfterContextLimit
	h := &handoff{tasks: a.Handoff.List(), snapshot: func() string { return rn.projectNow(snapshotAfterChecks) }}
	b.start(callID, rn, h)
	rn.setActiveBuilder(b)
	before := rn.projectNow(snapshotBeforeBuild)
	end := rn.runBuilder(ctx, b, task)
	if end.Reason == domain.EndFinished && h.missing() {
		end = rn.runBuilder(ctx, b, domain.ReportMissingPrompt(h.tasks))
	}
	rn.setActiveBuilder(nil)
	b.runner.endActiveRun()
	if h.checks != nil {
		rn.builderChecks = h.checks
	}
	if b.sink.err != nil && end.Reason != domain.EndCancelled {
		end = outputError(b.sink.err)
	}
	result := domain.BuildResult{Answer: b.sink.answer, End: end, Calls: b.sink.calls, Steers: b.sink.steers, Fresh: fresh, Handoff: h.result()}
	rn.noteBuildChanges(&result.Handoff.BuildChanges, before)
	rn.trace(buildReportKind, "call_id", callID, "tasks", len(result.Handoff.Tasks), "outcome", result.Handoff.Outcome(), "received", result.Handoff.Report != nil, "sent_back", result.Handoff.SentBack, "unchanged", result.Handoff.Unchanged, "changed_files", result.Handoff.ChangedCount, "edited_outside", len(result.Handoff.EditedOutside))
	switch end.Reason {
	case domain.EndContextLimit:
		rn.dropBuilder()
	case domain.EndLimit:
		rn.builderLimit = end.Limit
	}
	return result
}

func (rn *run) runBuilder(ctx context.Context, b *builder, text string) domain.RunEnd {
	end := b.runner.Run(ctx, domain.Prompt{Text: text})
	rn.noChannel += end.NoChannelDenials
	rn.unasked = domain.MergeUnasked(rn.unasked, end.Unasked)
	return end
}

type handoff struct {
	mu       sync.Mutex
	tasks    []permission.BuildTask
	report   *permission.BuildReport
	gaps     domain.ReportGaps
	sentBack bool
	outside  []string
	snapshot func() string
	checks   *passedChecks
}

type passedChecks struct {
	hooks    []domain.Hook
	snapshot string
}

func (h *handoff) receive(r permission.BuildReport) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	gaps := domain.CheckReport(h.tasks, r)
	h.report, h.gaps = &r, gaps
	if !gaps.Empty() && !h.sentBack {
		h.sentBack = true
		return domain.ReportSentBack(gaps, h.tasks), true
	}
	return domain.ReportAccepted(gaps), false
}

func (h *handoff) missing() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.report != nil || h.sentBack {
		return false
	}
	h.sentBack = true
	return true
}

func (h *handoff) result() domain.HandoffReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	return domain.HandoffReport{Tasks: h.tasks, Report: h.report, Gaps: h.gaps, SentBack: h.sentBack, EditedOutside: h.outside}
}

func (h *handoff) editedOutside(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Contains(h.outside, path) {
		h.outside = append(h.outside, path)
	}
}

func (rn *run) noteOutsideEdit(edit permission.EditChange) {
	h := rn.currentHandoff()
	if h == nil || edit.Location != permission.LocationOutside {
		return
	}
	path := edit.Path
	if edit.Target != "" {
		path = edit.Target
	}
	h.editedOutside(rn.shownPath(path))
}

func (rn *run) shownPath(path string) string {
	return rn.deps.Sanitizer.RevealLine(rn.hideAsShown(path))
}

func (rn *run) noteBuildChanges(c *domain.BuildChanges, before string) {
	if before == "" {
		return
	}
	after := rn.projectNow(snapshotAfterBuild)
	if c.Unchanged = after == before; c.Unchanged || after == "" {
		return
	}
	started := time.Now()
	changed, err := rn.deps.Snapshots.Changed(rn.ctx, before, after)
	if err != nil {
		rn.trace("snapshot", "of", comparisonOfBuild, "ok", false, "duration_ms", since(started), "error", domain.HideKeysInError(err, rn.cfg.HiddenKeys()).Error())
		return
	}
	slices.SortStableFunc(changed, func(a, b session.ChangedFile) int {
		return deletedFirst(a) - deletedFirst(b)
	})
	c.ChangedCount = len(changed)
	for _, f := range changed[:min(len(changed), maxRecordedFiles)] {
		c.ChangedFiles = append(c.ChangedFiles, domain.ChangedFile{Path: rn.shownPath(f.Path), How: string(f.Change)})
	}
}

func deletedFirst(f session.ChangedFile) int {
	if f.Change == session.FileDeleted {
		return 0
	}
	return 1
}

func (rn *run) projectNow(moment string) string {
	if rn.deps.Snapshots == nil {
		return ""
	}
	started := time.Now()
	id, err := rn.deps.Snapshots.Take(rn.ctx)
	rn.trace("snapshot", "of", moment, "ok", err == nil, "duration_ms", since(started))
	if err != nil {
		return ""
	}
	return id
}

func (rn *run) noteBuilderChecks(passed bool) {
	h := rn.currentHandoff()
	hooks := rn.hooksFor(rn.hookInput(domain.HookTurnEnd))
	if h == nil || len(hooks) == 0 {
		return
	}
	h.checks = &passedChecks{hooks: hooks}
	if passed {
		h.checks.snapshot = h.snapshot()
	}
}

func (rn *run) builderChecksHold() bool {
	c := rn.builderChecks
	if c == nil || c.snapshot == "" || rn.projectNow(snapshotAfterChecks) != c.snapshot {
		return false
	}
	for _, hook := range c.hooks {
		rn.noteCheckHook(hook)
	}
	if rn.task != nil {
		rn.task.checked = c.snapshot
	}
	return true
}

func (rn *run) buildDiff(ctx context.Context, path string) (string, error) {
	if rn.deps.Snapshots == nil {
		return "", errors.New("this session takes no snapshots of the project, so build_diff can't show changes")
	}
	if rn.task == nil || rn.task.before == "" {
		return "", nil
	}
	now, err := rn.deps.Snapshots.Take(ctx)
	if err != nil {
		return "", fmt.Errorf("taking a snapshot of the project: %w", err)
	}
	diff, err := rn.deps.Snapshots.Diff(ctx, rn.task.before, now, path)
	return rn.hideAsShown(diff), err
}

type builderStart int

const (
	startKept builderStart = iota
	startNew
	startAfterContextLimit
	startRestarted
)

func (rn *run) builderFor(callID string, restart bool) (*builder, builderStart, error) {
	r := rn.Runner
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.deps.BuilderTools == nil {
		return nil, startNew, errors.New("this session has no builder tools")
	}
	start := startNew
	switch {
	case restart && (r.builder != nil || r.builderResume != nil || r.builderFresh):
		start = startRestarted
	case r.builder != nil:
		return r.builder, startKept, nil
	case r.builderFresh:
		start = startAfterContextLimit
	}
	resumed := r.builderResume
	if restart {
		resumed = nil
	}
	b, err := rn.newBuilder(callID, resumed)
	if err != nil {
		return nil, startNew, err
	}
	r.builder = b
	r.builderResume, r.builderFresh = nil, false
	return r.builder, start, nil
}

func (rn *run) newBuilder(callID string, resumed *session.Resumed) (*builder, error) {
	sink := &builderSink{outer: rn.deps.Sink}
	b := &builder{sink: sink}
	deps := Deps{
		Provider:     rn.deps.Provider,
		Tools:        rn.deps.BuilderTools,
		Approver:     labelledApprover{inner: rn.deps.Approver, label: func(req *permission.ApprovalRequest) { req.Agent = domain.BuilderAgent }},
		Asker:        rn.deps.Asker,
		Sink:         sink,
		Hooks:        rn.deps.Hooks,
		Outputs:      rn.deps.Outputs,
		Tracer:       rn.deps.Tracer,
		Notes:        rn.deps.BuilderNotes,
		Watch:        rn.deps.Watch,
		Commits:      rn.deps.Commits,
		Instructions: rn.deps.Instructions,
		Filters:      rn.deps.Filters,
		Checks:       rn.deps.Checks,
		DoorCommands: rn.deps.DoorCommands,
		Sanitizer:    rn.deps.Sanitizer,
	}
	if rn.deps.Journal != nil {
		b.journal = &builderJournal{inner: rn.deps.Journal}
		deps.Journal = b.journal
	}
	cfg := Config{
		Model:                 rn.cfg.Model,
		System:                domain.BuilderSystemPrompt(rn.cfg.System),
		MaxOutputTokens:       rn.maxOutputTokens,
		Limits:                rn.limits,
		SessionID:             rn.cfg.SessionID,
		SessionRoot:           rn.cfg.SessionRoot,
		RootSpellings:         rn.cfg.RootSpellings,
		SavedOutput:           rn.cfg.SavedOutput,
		Hooks:                 rn.cfg.Hooks,
		ResendInterruptedOnce: rn.cfg.ResendInterruptedOnce,
		Tools:                 rn.deps.BuilderTools.Specs(),
		Instructions:          rn.cfg.Instructions,
		Skills:                rn.cfg.Skills,
		ParentCallID:          domain.BuilderAgent,
		HiddenKeys:            rn.cfg.HiddenKeys,
		WaysOn:                rn.cfg.WaysOn,
		ResumeCommand:         rn.cfg.ResumeCommand,
		Extensions:            rn.cfg.Extensions,
	}
	if resumed != nil {
		cfg.History = resumed.History
		cfg.SentInstructions = sentInstructions(resumed.Instructions)
		cfg.ResendBlocks = resumed.NoUserMessageSinceCompaction
		cfg.LastEnd = resumed.LastEnd
		cfg.ContextUsed = resumed.Context
		cfg.ContextFrom = resumed.ContextFrom
		cfg.Effort = resumed.Effort
		cfg.DropThinking = resumed.DropThinking
		cfg.ToldBefore = resumed.ToldBefore
		cfg.System, cfg.Tools = resumed.System, resumed.Tools
	} else if b.journal != nil {
		b.journal.parent = callID
		if _, err := b.journal.Append(session.Entry{Type: session.RecordBuilderStarted, RunID: rn.id, System: cfg.System, Tools: cfg.Tools}); err != nil {
			return nil, rn.unsaved(err)
		}
	}
	b.runner = NewRunner(deps, cfg)
	b.runner.parent = rn.Runner
	b.runner.changedTools = rn.changedTools
	return b, nil
}

func (b *builder) start(callID string, rn *run, h *handoff) {
	b.sink.start(callID)
	if b.journal != nil {
		b.journal.parent = callID
	}
	undone := rn.takeBuilderUndo()
	br := b.runner
	br.mu.Lock()
	defer br.mu.Unlock()
	br.cfg.ParentRunID, br.cfg.ParentCallID = rn.id, callID
	br.handoff = h
	br.awaitsRun = true
	br.cfg.Model, br.recordedModel = rn.cfg.Model, rn.cfg.Model
	br.maxOutputTokens = rn.maxOutputTokens
	br.lent = rn.budget
	br.pendingUndo = session.JoinNotices(br.pendingUndo, undone)
}

func (rn *run) takeBuilderUndo() string {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	text := rn.builderUndo
	rn.builderUndo = ""
	return text
}

func (rn *run) currentHandoff() *handoff {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	return rn.handoff
}

func (rn *run) setActiveBuilder(b *builder) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.activeBuilder = b
}

func (rn *run) dropBuilder() {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.builder, rn.builderFresh = nil, true
}

func (r *Runner) steerBuilder(text string) bool {
	r.mu.Lock()
	b := r.activeBuilder
	r.mu.Unlock()
	return b != nil && b.runner.Steer(text)
}

type builderSink struct {
	outer  ports.EventSink
	mu     sync.Mutex
	parent string
	answer string
	steers []string
	calls  int
	err    error
}

func (s *builderSink) start(callID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parent, s.answer, s.steers, s.calls, s.err = callID, "", nil, 0, nil
}

func (s *builderSink) Emit(ev domain.Event) error {
	s.mu.Lock()
	switch ev.Kind {
	case domain.EventRunEnd, domain.EventTextDelta, domain.EventSessionStarted:
		s.mu.Unlock()
		return nil
	case domain.EventUserMessage:
		if !ev.Steer {
			s.mu.Unlock()
			return nil
		}
		s.steers = append(s.steers, ev.Text)
	case domain.EventAssistantText:
		s.answer = ev.Text
	case domain.EventActionRequested:
		if ev.Action.Kind != permission.ActionBuildReport {
			s.calls++
		}
	}
	ev.ParentCallID = s.parent
	s.mu.Unlock()
	err := s.outer.Emit(ev)
	if err != nil {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
	}
	return err
}

type builderJournal struct {
	inner  sessionports.Journal
	parent string
}

func (j *builderJournal) Append(e session.Entry) (int64, error) {
	e.Agent, e.ParentCallID = session.AgentBuilder, j.parent
	return j.inner.Append(e)
}

func (j *builderJournal) AppendSync(e session.Entry) error {
	e.Agent, e.ParentCallID = session.AgentBuilder, j.parent
	return j.inner.AppendSync(e)
}

func (*builderJournal) Close() error {
	return nil
}
