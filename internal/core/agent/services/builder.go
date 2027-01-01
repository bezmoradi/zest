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
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var (
	_ ports.BuilderSwitch      = (*Runner)(nil)
	_ ports.BuilderModelSwitch = (*Runner)(nil)
)

const (
	buildReportKind = "build_report"

	snapshotBeforeBuild = "the project before the build"
	snapshotAfterBuild  = "the project after the build"
	snapshotAfterChecks = "the project after the checks"
	comparisonOfBuild   = "the files the build changed"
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
	if r.busy() {
		return ErrBusy
	}
	if on == r.builderOn {
		return nil
	}
	r.builderOn = on
	return nil
}

func (r *Runner) SetBuilderModel(model string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
		return ErrBusy
	}
	r.cfg.BuilderModel = model
	return nil
}

func (rn *run) builderModel() string {
	model, _ := domain.HelperModel(rn.cfg.BuilderModel, rn.cfg.Model)
	return model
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

type handoff struct {
	mu       sync.Mutex
	tasks    []permission.BuildTask
	report   *permission.BuildReport
	gaps     domain.ReportGaps
	sentBack bool
	outside  []string
	late     int
	snapshot func() string
	checks   *passedChecks

	corrections *corrections
	voided      bool
	wasSentBack bool
}

type passedChecks struct {
	hooks    []domain.Hook
	snapshot string
}

func (h *handoff) receive(r permission.BuildReport) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	gaps := domain.CheckReport(h.tasks, r)
	h.report, h.gaps, h.voided, h.late = &r, gaps, false, 0
	if !gaps.Empty() && !h.sentBack {
		h.sentBack = true
		return domain.ReportSentBack(gaps, h.tasks), true
	}
	return domain.ReportAccepted(gaps), false
}

func (h *handoff) missing() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.report != nil || h.sentBack {
		return ""
	}
	h.sentBack = true
	if h.voided {
		return domain.CorrectedReportPrompt(h.tasks)
	}
	return domain.ReportMissingPrompt(h.tasks)
}

func (h *handoff) corrected() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.report == nil {
		return
	}
	h.report, h.gaps, h.voided, h.late = nil, domain.ReportGaps{}, true, 0
	h.wasSentBack, h.sentBack = h.wasSentBack || h.sentBack, false
}

func (h *handoff) result() domain.HandoffReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	return domain.HandoffReport{Tasks: h.tasks, Report: h.report, Gaps: h.gaps, SentBack: h.sentBack || h.wasSentBack, EditedOutside: h.outside, CallsAfterReport: h.late, Voided: h.voided}
}

func (h *handoff) editedOutside(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Contains(h.outside, path) {
		h.outside = append(h.outside, path)
	}
}

func (h *handoff) worked() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.report != nil {
		h.late++
	}
}

func (rn *run) noteBuilderWork(a permission.Action, out domain.Outcome) {
	if h := rn.currentHandoff(); h != nil && domain.CouldChangeSomething(a, out) {
		h.worked()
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
	after := rn.projectNow(rn.ctx, snapshotAfterBuild)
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
	for i, f := range changed {
		if domain.RecordsChangedFile(i, f.Path) {
			c.ChangedFiles = append(c.ChangedFiles, domain.ChangedFile{Path: rn.shownPath(f.Path), How: string(f.Change)})
		}
	}
}

func deletedFirst(f session.ChangedFile) int {
	if f.Change == session.FileDeleted {
		return 0
	}
	return 1
}

func (rn *run) projectNow(ctx context.Context, moment string) string {
	if rn.deps.Snapshots == nil {
		return ""
	}
	started := time.Now()
	id, err := rn.deps.Snapshots.Take(ctx)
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
	if c == nil || c.snapshot == "" || rn.projectNow(rn.ctx, snapshotAfterChecks) != c.snapshot {
		return false
	}
	for _, hook := range c.hooks {
		rn.noteCheckHook(hook)
	}
	if rn.task != nil || rn.reopenTask() {
		rn.task.checked = c.snapshot
	}
	return true
}

func (rn *run) buildDiff(ctx context.Context, path string) (string, error) {
	if rn.deps.Snapshots == nil {
		return "", errors.New(noSnapshots + " of the project and build_diff can't show changes")
	}
	before, began, unfinished := rn.diffStart()
	switch {
	case !began:
		return "", nil
	case before == "":
		return "", errors.New(domain.NoSnapshotBefore)
	}
	now, err := rn.deps.Snapshots.Take(ctx)
	if err != nil {
		return "", fmt.Errorf("taking a snapshot of the project: %w", err)
	}
	diff, err := rn.deps.Snapshots.Diff(ctx, before, now, path)
	diff = rn.hideAsShown(diff)
	if unfinished && err == nil {
		diff = domain.UnfinishedDiff(diff)
	}
	return diff, err
}

func (rn *run) diffStart() (before string, began, unfinished bool) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	if j := rn.job; j != nil {
		return j.since, true, !j.ended
	}
	switch {
	case rn.delivered != nil:
		return rn.delivered.Before, true, false
	case rn.task != nil:
		return rn.task.before, true, false
	}
	return "", false, false
}

type builderStart int

const (
	startKept builderStart = iota
	startNew
	startAfterContextLimit
	startRestarted
	startAfterCrash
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
	case restart && (r.builder != nil || r.builderResume != nil || r.builderLost != startKept):
		start = startRestarted
	case r.builder != nil:
		return r.builder, startKept, nil
	case r.builderLost != startKept:
		start = r.builderLost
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
	r.builderResume, r.builderLost = nil, startKept
	return r.builder, start, nil
}

func (rn *run) newBuilder(callID string, resumed *session.Resumed) (*builder, error) {
	oldChat, err := rn.deps.BuilderOldChats.ChatFolder(rn.cfg.SessionID)
	if err != nil {
		return nil, err
	}
	oldChats := rn.deps.BuilderOldChats
	unkept := oldChats.KeepChats(rn.cfg.SessionID, compactionsOf(resumed))
	if unkept != nil {
		oldChat, oldChats = "", nil
	}
	sink := &builderSink{outer: rn.deps.Sink}
	b := &builder{sink: sink}
	deps := Deps{
		Provider:     rn.deps.Provider,
		Tools:        rn.deps.BuilderTools,
		Approver:     labelledApprover{inner: rn.deps.Approver, label: func(req *permission.ApprovalRequest) { req.Agent, req.Asks = domain.BuilderAgent, sink.asks }},
		Turns:        rn.deps.Turns,
		Asker:        builderAsker{inner: rn.deps.Asker, asks: sink.asks},
		Sink:         sink,
		Hooks:        rn.deps.Hooks,
		Outputs:      rn.deps.Outputs,
		OldChats:     oldChats,
		Tracer:       rn.deps.Tracer,
		Notes:        rn.deps.BuilderNotes,
		Watch:        rn.deps.Watch,
		Commits:      rn.deps.Commits,
		Instructions: rn.deps.Instructions,
		Filters:      rn.deps.Filters,
		Checks:       rn.deps.Checks,
		DoorCommands: rn.deps.DoorCommands,
		Sanitizer:    rn.deps.Sanitizer,
		TypedText:    rn.deps.TypedText,
	}
	if rn.deps.Journal != nil {
		b.journal = &builderJournal{inner: rn.deps.Journal}
		deps.Journal = b.journal
	}
	cfg := Config{
		Model:                 rn.builderModel(),
		System:                domain.BuilderSystemPrompt(rn.cfg.System),
		MaxOutputTokens:       rn.maxOutputTokens,
		InstructionsMaxBytes:  rn.cfg.InstructionsMaxBytes,
		Limits:                rn.limits,
		SessionID:             rn.cfg.SessionID,
		SessionRoot:           rn.cfg.SessionRoot,
		RootSpellings:         rn.cfg.RootSpellings,
		SavedOutput:           rn.cfg.SavedOutput,
		OldChat:               oldChat,
		Hooks:                 rn.cfg.Hooks,
		ResendInterruptedOnce: true,
		Tools:                 rn.deps.BuilderTools.Specs(),
		Instructions:          rn.cfg.Instructions,
		Skills:                rn.cfg.Skills,
		ParentCallID:          domain.BuilderAgent,
		HiddenKeys:            rn.cfg.HiddenKeys,
		ResumeCommand:         rn.cfg.ResumeCommand,
		Extensions:            rn.cfg.Extensions,
		OwnServer:             rn.cfg.OwnServer,
	}
	if resumed != nil {
		cfg.History = resumed.History
		cfg.SentInstructions = sentInstructions(resumed.Instructions)
		cfg.ResendBlocks = resumed.NoUserMessageSinceCompaction
		cfg.LastEnd = resumed.LastEnd
		cfg.ContextUsed = resumed.Context
		cfg.ContextFrom = resumed.ContextFrom
		cfg.JustCompacted = resumed.JustCompacted
		cfg.Compactions = resumed.Compactions
		cfg.Effort = resumed.Effort
		cfg.DropThinking = resumed.DropThinking
		cfg.ToldBefore = resumed.ToldBefore
		cfg.System, cfg.ToolsDeclared = resumed.System, conversation.ToolsAtStart(resumed.History, resumed.Tools)
	} else if b.journal != nil {
		b.journal.parent = callID
		if _, err := b.journal.Append(session.Entry{Type: session.RecordBuilderStarted, RunID: rn.id, System: cfg.System, Tools: cfg.Tools}); err != nil {
			return nil, rn.unsaved(err)
		}
	}
	b.runner = NewRunner(deps, cfg)
	b.runner.parent, b.runner.changing = rn.Runner, rn.changing
	b.runner.changedTools, b.runner.cutTold = rn.changedTools, rn.cutTold
	if unkept != nil {
		b.runner.blockWarnings = []string{domain.BuilderOldChatWarning(unkept)}
	}
	return b, nil
}

func compactionsOf(resumed *session.Resumed) []int64 {
	if resumed == nil {
		return nil
	}
	seqs := make([]int64, len(resumed.Compactions))
	for i, c := range resumed.Compactions {
		seqs[i] = c.Seq
	}
	return seqs
}

func (b *builder) start(callID string, rn *run, j *job) {
	b.sink.start(j)
	if b.journal != nil {
		b.journal.parent = callID
	}
	undone := rn.takeBuilderUndo()
	br := b.runner
	br.mu.Lock()
	defer br.mu.Unlock()
	br.cfg.ParentRunID, br.cfg.ParentCallID = rn.id, callID
	j.handoff.corrections = j.corrections
	br.handoff, br.asked = j.handoff, nil
	br.cfg.Model, br.recordedModel = rn.builderModel(), rn.builderModel()
	br.cfg.WaysOn = rn.cfg.WaysOn.ForModel(rn.cfg.BuilderModel != "")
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

func lostBuilder(atContextLimit bool) builderStart {
	if atContextLimit {
		return startAfterContextLimit
	}
	return startKept
}

func (rn *run) dropBuilder(next builderStart) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.builder, rn.builderLost = nil, next
}

type builderSink struct {
	outer  ports.EventSink
	mu     sync.Mutex
	parent string
	job    *job
	answer string
	calls  int
	err    error
}

func (s *builderSink) start(j *job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parent, s.job, s.answer, s.calls, s.err = j.callID, j, "", 0, nil
}

func (s *builderSink) asks(on bool) {
	s.mu.Lock()
	j := s.job
	s.mu.Unlock()
	j.progress.ask(on)
}

func (s *builderSink) Emit(ev domain.Event) error {
	s.mu.Lock()
	s.job.progress.note(ev)
	switch ev.Kind {
	case domain.EventRunEnd, domain.EventTextDelta, domain.EventSessionStarted:
		s.mu.Unlock()
		return nil
	case domain.EventUserMessage:
		s.job.begun()
		s.mu.Unlock()
		return nil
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
