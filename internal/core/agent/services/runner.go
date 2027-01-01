package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	resendBackoff = 2 * time.Second
	badRequest    = 400

	thinkingRefusedHint = "\nthe API refuses this conversation also without its earlier thinking, so sending it again fails the same way; "
	maybeToolChangeHint = "\nthis endpoint may not support tools changed in the middle of a conversation; "
	toolChangeHint      = "\nthis endpoint can't take tools changed in the middle of a conversation; "

	emptyAnswerNotice = "the model answered with nothing; send another prompt to go on"
)

type Deps struct {
	Provider conversationports.Provider
	Tools    ports.ToolRegistry
	OwnShell ports.OwnShell
	Approver permissionports.Approver
	Asker    ports.Questioner
	Turns    *permission.Turns
	Sink     ports.EventSink
	Journal  sessionports.Journal
	Hooks    ports.HookRunner
	Outputs  sessionports.OutputStore
	OldChats sessionports.OldChats

	ExploreTools    ports.ToolRegistry
	ExploreApprover permissionports.Approver
	Tracer          contracts.Tracer

	Changes            ports.ChangeFinder
	Commits            ports.CommitReader
	ReviewTools        ports.ToolRegistry
	FindingsTool       ports.FindingsTool
	ReviewPrompts      domain.ReviewPrompts
	ReviewInstructions ports.ProjectInstructions
	Reviews            sessionports.ReviewStore
	AgentTools         ports.ToolRegistry
	AgentFiles         ports.AgentFiles
	Notes              ports.SessionNotes
	Watch              ports.ShellWatch
	Snapshots          sessionports.Snapshots
	OtherSessions      func(from, to time.Time) ([]string, error)
	Instructions       ports.ProjectInstructions
	BuilderTools       ports.ToolRegistry
	BuilderNotes       ports.SessionNotes
	BuilderOldChats    sessionports.OldChats

	Filters      ports.FilterRunner
	Checks       ports.CheckRunner
	DoorCommands ports.DoorCommands
	Sanitizer    contracts.Sanitizer
	TypedText    func(message string) string
}

type Config struct {
	Model                 string
	RecordedModel         string
	Continued             bool
	ExploreModel          string
	BuilderModel          string
	System                string
	MaxOutputTokens       int
	InstructionsMaxBytes  int
	Limits                domain.Limits
	ChecksMustFinish      bool
	SessionID             string
	SessionRoot           string
	RootSpellings         []string
	SavedOutput           string
	OldChat               string
	Web                   bool
	WebDeclared           bool
	ToolsDeclared         []conversation.ToolSpec
	ToldBefore            conversation.Told
	DropThinking          bool
	Hooks                 []domain.Hook
	ResendInterruptedOnce bool
	Tools                 []conversation.ToolSpec
	History               []conversation.Message
	AskAgain              []session.Action
	ChangedTools          []ChangedTool
	Instructions          domain.Instructions
	SentInstructions      []domain.InstructionsSent
	Skills                string
	ResendBlocks          bool
	ResendNotes           bool
	Autopilot             bool
	ReadOnly              bool
	LeftReadOnly          bool
	LastEnd               string
	ContextUsed           int64
	LastActivity          time.Time
	Forked                bool
	ContextFrom           int
	JustCompacted         bool
	Compactions           []session.Compaction
	Effort                conversation.Effort
	ParentCallID          string
	ParentRunID           string
	NeverAsks             string
	PendingReview         string
	PendingAgents         []domain.AgentAnswer
	PendingCommands       []domain.RanCommand
	MaxCommandBytes       int
	PendingUndo           string
	Undoable              []session.Undoable
	Undone                bool
	PassedOver            bool
	ReviewRan             bool
	Worked                bool
	EarlierPrompts        []string
	Asked                 []askedMessage
	HiddenKeys            func() []string
	WaysOn                domain.WaysOn
	SizeKey               func(model string) string
	OwnServer             bool
	OneAtATime            bool
	ResumeCommand         string
	Builder               bool
	LeftBuilder           bool
	BuilderState          *session.Resumed
	BuilderFresh          bool
	BuilderUndo           string
	BuildsAside           bool
	PendingBuild          *session.PendingBuild
	Delivered             *session.PendingBuild
	LastPolicy            *session.Policy
	Extensions            []domain.ActiveExtension
	NoFilters             bool
	AnswerBegun           func()
	Brief                 bool
	ChangesClosed         bool
	BeforeChange          func() error
}

type Runner struct {
	deps             Deps
	cfg              Config
	tools            []conversation.ToolSpec
	messages         []conversation.Message
	priceNoticeShown bool
	sizeNoticeShown  bool
	cut              domain.CutWatch
	cutTold          *atomic.Bool
	overheadChecked  bool
	unsure           []session.Action
	compactAt        int64
	measuredLen      int
	resendBlocks     bool
	resendNotes      bool
	notesNudged      bool
	lastActivity     time.Time
	entered          map[string]bool
	sentFolders      []domain.InstructionsSent
	instructionBytes int
	unsavedChats     []unsavedChat
	oldChatSaved     bool
	oldChatFailed    bool
	blockWarnings    []string

	journalStopped   atomic.Bool
	mu               sync.Mutex
	autopilot        bool
	readOnly         bool
	recordedReadOnly bool
	activeRun        string
	steers           []domain.Prompt
	steerWake        chan struct{}
	lastEnd          string
	lastResendable   bool
	maxOutputTokens  int
	limits           domain.Limits
	messageBudget    *domain.Budget
	recordedModel    string
	contextUsed      int64
	compacted        bool
	justCompacted    bool
	review           *reviewRun
	pendingReview    string
	pendingAgents    []domain.AgentAnswer
	pendingCommands  []domain.RanCommand
	typed            []string
	asked            []askedMessage
	helpers          exploreHelpers
	pendingUndo      string
	undoable         []session.Undoable
	snapshotFailure  string
	toldLeftOut      map[string]bool
	waiting          map[string]map[string]string
	backgroundErr    error
	warm             chan struct{}
	stopWarm         context.CancelFunc
	builderOn        bool
	recordedBuilder  bool
	toldBefore       conversation.Told
	dropThinking     bool
	builder          *builder
	builderResume    *session.Resumed
	builderLost      builderStart
	delivered        *session.PendingBuild
	handoff          *handoff
	builderUndo      string
	lastPolicy       *session.Policy
	undone           bool
	passed           bool
	reviewRan        atomic.Bool
	passedOver       map[string]bool
	unchanged        map[string]bool
	asBefore         bool
	edited           []string
	parent           *Runner
	changedTools     *changedTools
	effort           conversation.Effort
	effortModel      string
	measured         conversation.Measured
	lent             *domain.Budget
	worked           atomic.Bool
	denials          int
	noLongerFits     bool
	findings         *findingsIntake
	successor        *Runner
	job              *job
	held             bool
	changing         *turns
}

var (
	_ ports.Runner                   = (*Runner)(nil)
	_ permissionports.AutopilotStore = (*Runner)(nil)
	_ ports.LimitsSwitch             = (*Runner)(nil)
	_ ports.ContextView              = (*Runner)(nil)
	_ ports.Reviewer                 = (*Runner)(nil)
	_ ports.AgentRunner              = (*Runner)(nil)
)

func NewRunner(deps Deps, cfg Config) *Runner {
	tools := deps.Tools.Specs()
	if cfg.Tools != nil {
		tools = slices.Clone(cfg.Tools)
	}
	if cfg.ToolsDeclared == nil {
		cfg.ToolsDeclared = tools
	}
	entered, used := map[string]bool{}, cfg.Instructions.Bytes
	for _, sent := range cfg.SentInstructions {
		for _, f := range sent.Folders {
			entered[f] = true
		}
		for _, f := range sent.Files {
			used += f.Bytes
		}
	}
	r := &Runner{
		entered:          entered,
		sentFolders:      slices.Clone(cfg.SentInstructions),
		instructionBytes: used,
		deps:             deps,
		cfg:              cfg,
		unsure:           slices.Clone(cfg.AskAgain),
		tools:            tools,
		messages:         slices.Clone(cfg.History[min(cfg.ContextFrom, len(cfg.History)):]),
		measuredLen:      len(cfg.History) - min(cfg.ContextFrom, len(cfg.History)),
		autopilot:        cfg.Autopilot,
		readOnly:         cfg.ReadOnly || cfg.LeftReadOnly && !cfg.Continued,
		recordedReadOnly: cfg.LeftReadOnly,
		lastEnd:          cfg.LastEnd,
		lastActivity:     cfg.LastActivity,
		resendBlocks:     cfg.ResendBlocks,
		resendNotes:      cfg.ResendNotes,
		maxOutputTokens:  cfg.MaxOutputTokens,
		limits:           cfg.Limits,
		recordedModel:    cmp.Or(cfg.RecordedModel, cfg.Model),
		contextUsed:      cfg.ContextUsed,
		compacted:        cfg.ContextFrom > 0,
		justCompacted:    cfg.JustCompacted,
		pendingReview:    cfg.PendingReview,
		pendingAgents:    slices.Clone(cfg.PendingAgents),
		pendingCommands:  slices.Clone(cfg.PendingCommands),
		pendingUndo:      cfg.PendingUndo,
		undoable:         slices.Clone(cfg.Undoable),
		undone:           cfg.Undone,
		passed:           cfg.PassedOver,
		builderOn:        cfg.Builder,
		recordedBuilder:  cfg.LeftBuilder,
		toldBefore:       cfg.ToldBefore,
		dropThinking:     cfg.DropThinking,
		builderResume:    cfg.BuilderState,
		builderLost:      lostBuilder(cfg.BuilderFresh),
		delivered:        cfg.Delivered,
		builderUndo:      cfg.BuilderUndo,
		lastPolicy:       cfg.LastPolicy,
		changedTools:     newChangedTools(cfg.ChangedTools),
		cutTold:          new(atomic.Bool),
		changing:         newTurns(),
		job:              restoredJob(cfg.PendingBuild),
		asked:            slices.Clone(cfg.Asked),
		effort:           conversation.Effort{Start: cmp.Or(cfg.Effort.Start, conversation.EffortDefault), Top: cfg.Effort.Top},
	}
	if deps.OldChats != nil {
		r.unsavedChats = chatsToSave(cfg)
	}
	if cfg.Effort.Top != "" {
		r.effortModel = cfg.Model
	}
	r.worked.Store(cfg.Worked)
	r.reviewRan.Store(cfg.ReviewRan)
	return r
}

type run struct {
	*Runner
	*work
	ctx              context.Context
	id               string
	maxOutputTokens  int
	nudgePending     bool
	noChannel        int
	unasked          []domain.Unasked
	checkHooks       []domain.Hook
	builderChecks    *passedChecks
	unfinishedChecks []domain.HookRun
	checkFiles       domain.CheckFiles
	continued        int
	textErr          error
	streamed         conversation.TextParts
	usageMu          sync.Mutex
	stopHelpers      context.CancelCauseFunc
	helperEvents     map[string][]domain.Event
	replies          int
	shown            map[string]bool
	reply            string
	readOnlyRun      bool
	builderRun       bool
	builderLimit     domain.LimitKind
	compactInReply   bool
	failedCompaction string
	prompt           string
	task             *task
	doors            *doorKeeper
	reading          bool
	unread           int64
	helpersLeft      int
}

func (r *Runner) Run(ctx context.Context, prompt domain.Prompt) domain.RunEnd {
	if err := r.CanSend(prompt); err != nil {
		return refusedEnd(err)
	}
	r.hold(false)
	return r.execute(ctx, func(rn *run) domain.RunEnd {
		return rn.loop(prompt)
	})
}

func (r *Runner) Retry(ctx context.Context) domain.RunEnd {
	if err := r.CanRetry(); err != nil {
		return refusedEnd(err)
	}
	r.hold(false)
	return r.execute(ctx, func(rn *run) domain.RunEnd {
		rn.prompt = r.lastTyped()
		if end, ok := rn.deliverReport(); !ok {
			return end
		}
		return rn.turns()
	})
}

func (r *Runner) execute(ctx context.Context, body func(*run) domain.RunEnd) domain.RunEnd {
	rn, err := r.newRun(ctx)
	if err != nil {
		return refusedEnd(err)
	}
	r.countFor(rn.budget)
	return r.runClaimed(rn, body)
}

func (r *Runner) runClaimed(rn *run, body func(*run) domain.RunEnd) domain.RunEnd {
	defer r.endActiveRun()
	started := time.Now()
	rn.traceStart()
	end := rn.endRun(rn.finishTask(rn.summarize(body(rn))))
	rn.trace("run_end", "reason", end.Reason.String(), "exit_code", end.ExitCode, "duration_ms", since(started))
	return end
}

func (rn *run) endRun(end domain.RunEnd) domain.RunEnd {
	r := rn.Runner
	if err := r.closeHelpers(); err != nil && end.Reason != domain.EndCancelled {
		end = outputError(err)
	}
	r.setLastEnd(end)
	r.denials = rn.noChannel
	if end.Limit == domain.LimitRepeats && r.lent == nil {
		rn.budget.StopForRepeats()
	}
	if end.Reason != domain.EndFinished && end.Reason != domain.EndLimit {
		r.hold(true)
	}
	end.NoChannelDenials = rn.noChannel
	end.Unasked = rn.unasked
	end.CheckFiles = rn.checkFiles
	end.ExitCode = domain.ExitCodeFor(end)
	if err := rn.record(endRecord(end)); err != nil {
		if end.Reason == domain.EndCancelled || end.Reason == domain.EndError {
			end = alsoUnsaved(end, err)
		} else {
			end = journalEnd(err)
			end.NoChannelDenials = rn.noChannel
			end.Unasked = rn.unasked
			end.CheckFiles = rn.checkFiles
			end.ExitCode = domain.ExitCodeFor(end)
		}
	}
	if err := r.emit(domain.Event{Kind: domain.EventRunEnd, End: end}); err != nil && end.Reason != domain.EndCancelled {
		end = domain.RunEnd{
			Reason:           domain.EndError,
			Message:          fmt.Sprintf("writing output: %v", err),
			NoChannelDenials: rn.noChannel,
			Unasked:          rn.unasked,
			CheckFiles:       rn.checkFiles,
		}
		end.ExitCode = domain.ExitCodeFor(end)
	}
	return end
}

func (rn *run) loop(prompt domain.Prompt) domain.RunEnd {
	prompt, hidden := prompt.WithoutKeys(rn.cfg.HiddenKeys())
	if hidden != "" && rn.cfg.ParentCallID == "" {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: hidden}); err != nil {
			return outputError(err)
		}
	}
	rn.prompt = prompt.Shown()
	if err := rn.warnOverhead(); err != nil {
		return outputError(err)
	}
	if end, ok := rn.compactIfDue(); !ok {
		return end
	}
	rn.compactAt = 0
	rn.delivered = nil
	rn.worked.Store(false)
	if !rn.forBuilder() && !rn.hasJob() {
		rn.asked = nil
	}
	if end, ok := rn.deliverReport(); !ok {
		return end
	}
	sent, typed := prompt.Text, prompt.Typed
	now := time.Now()
	update := rn.dueUpdate(now)
	dated := rn.datedNote(update, now)
	ran := rn.ownCommandsNote()
	var notes []string
	for _, note := range []string{dated, rn.undoNotice(), update.text, rn.reviewNote(), rn.agentsNote(), ran.Text, rn.builderNote(), prompt.Note} {
		if note != "" {
			notes = append(notes, note)
		}
	}
	note := domain.HideKeysInProse(strings.Join(notes, "\n\n"), rn.cfg.HiddenKeys())
	if note != "" {
		sent, typed = note+"\n\n"+prompt.Text, prompt.Shown()
	}
	oldChat := rn.oldChatBlock(rn.resendBlocks)
	switch {
	case len(rn.messages) == 0 || rn.resendBlocks:
		sent = domain.WithBlocks(sent, update.blocks, rn.notesBlock(len(rn.messages) > 0), oldChat, rn.askedBlock(oldChat))
	case rn.resendNotes:
		sent = domain.WithBlocks(sent, update.blocks, rn.notesBlock(true), oldChat)
	default:
		sent = domain.WithBlocks(sent, update.blocks, oldChat)
	}
	sent = domain.HideKeysInProse(sent, rn.cfg.HiddenKeys())
	if typed == "" && rn.cfg.ParentCallID == "" && session.StripBlocks(sent, rn.deps.TypedText) != prompt.Text {
		typed = prompt.Text
	}
	seq, err := rn.recordSeq(session.Entry{Type: session.RecordUserMessage, Text: sent, Typed: typed, ByUser: prompt.ByUser, Note: note, FromZest: prompt.FromZest, Images: prompt.Images, Date: update.date, Mode: update.mode, Web: update.web, ToolChanges: update.tools, Guide: update.guide})
	if err != nil {
		return journalEnd(err)
	}
	said := conversation.UserMessage(sent, prompt.Images)
	said.ByUser, said.Note = prompt.ByUser, note
	if prompt.FromZest {
		said.From = conversation.SpeakerZest
	}
	rn.appendSaved(update, said)
	rn.blocksSent()
	rn.resendNotes = false
	rn.notesSaved()
	if err := rn.emit(domain.Event{Kind: domain.EventUserMessage, Text: prompt.Shown(), Skill: prompt.Skill, Seq: seq}); err != nil {
		return outputError(err)
	}
	if left := ran.LeftOut(); left != "" {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: left, Own: []string{domain.OwnOutputCut}}); err != nil {
			return outputError(err)
		}
	}
	if !prompt.FromZest {
		rn.askedFor(prompt.Text, said)
	}
	rn.addTyped(domain.WithImageCount(prompt.Shown(), len(prompt.Images)))
	if rn.ctx.Err() == nil {
		if end, ok, _ := rn.applySteers(); !ok {
			return end
		}
	}
	return rn.turns()
}

func (rn *run) reopenedNote(now time.Time) string {
	if rn.lastActivity.IsZero() {
		return ""
	}
	return domain.ReopenedNote(rn.lastActivity, now, rn.cfg.Forked)
}

func (rn *run) datedNote(u update, now time.Time) string {
	return cmp.Or(rn.reopenedNote(now), domain.DateNote(u.date))
}

func (rn *run) awaitsServerTool() bool {
	return rn.deps.Provider.AwaitsServerTool(rn.messages)
}

func (rn *run) notesSaved() {
	rn.lastActivity = time.Time{}
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.pendingUndo = ""
	rn.pendingReview, rn.pendingAgents, rn.pendingCommands = "", nil, nil
}

func (rn *run) turns() domain.RunEnd {
	for {
		if end, ok := rn.compactIfDue(); !ok {
			return end
		}
		if err := rn.sendBlocksIfDue(); err != nil {
			return journalEnd(err)
		}
		if end, ok := rn.deliverShellNotices(); !ok {
			return end
		}
		if err := rn.warnBlocks(); err != nil {
			return outputError(err)
		}
		nudged := rn.nudgeNotesIfDue()
		resp, end, ok := rn.request(turnRequest)
		if nudged {
			if err := rn.settleNudge(ok); err != nil {
				return journalEnd(err)
			}
		}
		if !ok {
			if end, ok = rn.compactRefused(end); !ok {
				return end
			}
			continue
		}
		if err := rn.tellUnknownSize(); err != nil {
			return outputError(err)
		}
		if resp.CompactionFailed {
			if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: rn.autoCompactionFailedNotice()}); err != nil {
				return outputError(err)
			}
		}
		switch resp.Stop.Kind {
		case conversation.StopFinished:
			if len(resp.Message.ToolCalls()) > 0 {
				return rn.discard(resp, session.DiscardUnexpectedStop, domain.RunEnd{Reason: domain.EndUnexpectedStop, Message: "the model ended its reply while asking for a tool; its reply was discarded and no tool ran"})
			}
			if end, ok := rn.keep(resp); !ok {
				return end
			}
			if end, ok, steered := rn.applySteers(); !ok {
				return end
			} else if steered {
				continue
			}
			end, again := rn.turnEnd()
			if !again && end.Reason == domain.EndFinished {
				steerEnd, ok, steered := rn.applySteers()
				if !ok {
					return steerEnd
				}
				again = steered
			}
			if !again {
				if end.Reason == domain.EndFinished {
					rn.worked.Store(false)
				}
				return end
			}
		case conversation.StopToolUse:
			if id, repeated := domain.RepeatedCallID(resp.Message); repeated {
				return rn.discard(resp, session.DiscardRepeatedCallID, domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("the model's response repeats tool call ID %q; no tool ran", id)})
			}
			if len(resp.Message.ToolCalls()) == 0 {
				return rn.discard(resp, session.DiscardUnexpectedStop, domain.RunEnd{Reason: domain.EndUnexpectedStop, Message: "the model stopped for tool use but asked for no tool; its reply was discarded"})
			}
			if end, ok := rn.keep(resp); !ok {
				return end
			}
			end, stop := rn.runCalls(resp)
			if rn.findings.over() && end.Reason != domain.EndError {
				return domain.RunEnd{Reason: domain.EndFinished}
			}
			if stop {
				return end
			}
			if rn.awaitsServerTool() {
				continue
			}
			if end, ok, _ := rn.applySteers(); !ok {
				return end
			}
		case conversation.StopPaused:
			if len(resp.Message.ToolCalls()) > 0 {
				return rn.discard(resp, session.DiscardUnexpectedStop, domain.RunEnd{Reason: domain.EndUnexpectedStop, Message: "the model paused its turn while asking for a tool; its reply was discarded and no tool ran"})
			}
			if end, ok := rn.keep(resp); !ok {
				return end
			}
		case conversation.StopCompacted:
			if end, ok := rn.keep(resp); !ok {
				return end
			}
		case conversation.StopCompactionFailed:
			if err := rn.record(asCompaction(rn.discardedRecord(resp, session.DiscardCompaction))); err != nil {
				return journalEnd(err)
			}
			rn.measure(resp.Usage, false)
			rn.measuredLen = len(rn.messages)
			rn.compactInReply = true
		case conversation.StopOutputLimit:
			if end, again := rn.outputLimit(resp); !again {
				return end
			}
		case conversation.StopRefused:
			return rn.discard(resp, session.DiscardRefused, domain.RunEnd{Reason: domain.EndRefused, Message: withDetail("the model refused to continue; no tool ran", resp.Stop.Detail)})
		case conversation.StopContextLimit:
			return rn.discard(resp, session.DiscardContextLimit, rn.contextLimitEnd("no tool ran", resp.Stop.Detail))
		default:
			return rn.discard(resp, session.DiscardUnexpectedStop, domain.RunEnd{Reason: domain.EndUnexpectedStop, Message: fmt.Sprintf("unexpected stop reason %q; no tool ran", resp.Stop.Raw)})
		}
	}
}

func (rn *run) keep(resp conversation.Response) (domain.RunEnd, bool) {
	seq, err := rn.recordSeq(keptRecord(resp))
	if err != nil {
		return journalEnd(err), false
	}
	rn.measure(resp.Usage, true)
	rn.answerFits()
	rn.failedCompaction = ""
	if resp.Usage.Compactions > 0 {
		rn.startAt(resp.Message, 0, false, seq)
	} else {
		rn.say(resp.Message)
		rn.measuredLen = len(rn.messages)
	}
	err = rn.emitKept(resp)
	if err == nil {
		return domain.RunEnd{}, true
	}
	if calls := resp.Message.ToolCalls(); len(calls) > 0 {
		for _, c := range calls {
			err = errors.Join(err, rn.recordResult(c.ID, notRun(domain.NotRunInterrupted)))
		}
		rn.say(conversation.ToolResults(notRunResults(calls, domain.NotRunInterrupted)))
	}
	return outputError(err), false
}

func (rn *run) emitKept(resp conversation.Response) error {
	if rn.textErr != nil {
		return rn.textErr
	}
	if resp.Usage.Compactions > 0 {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: compactedNotice(rn.conversation(), "")}); err != nil {
			return err
		}
	}
	text := resp.Message.Text()
	if resp.Stop.Kind == conversation.StopFinished && strings.TrimSpace(text) == "" {
		return rn.emit(domain.Event{Kind: domain.EventNotice, Text: emptyAnswerNotice})
	}
	if text != "" {
		return rn.emit(domain.Event{Kind: domain.EventAssistantText, Text: text})
	}
	return nil
}

func (rn *run) discard(resp conversation.Response, reason session.DiscardReason, end domain.RunEnd) domain.RunEnd {
	err := rn.record(rn.discardedRecord(resp, reason))
	rn.measure(resp.Usage, false)
	rn.measuredLen = len(rn.messages)
	rn.emitText(conversation.TextDelta{Discard: true})
	if err != nil {
		return journalEnd(err)
	}
	if rn.textErr != nil {
		return outputError(rn.textErr)
	}
	return end
}

type requestKind int

const (
	turnRequest requestKind = iota
	summaryRequest
)

func (rn *run) request(kind requestKind) (conversation.Response, domain.RunEnd, bool) {
	resent := false
	for {
		rn.takeLimits()
		if kind == turnRequest {
			if limit := rn.budget.BeforeRequest(); limit != domain.LimitNone {
				return conversation.Response{}, rn.limitEnd(limit), false
			}
		}
		if rn.ctx.Err() != nil {
			return conversation.Response{}, domain.CancelledEnd(), false
		}
		if err := rn.tellEffort(); err != nil {
			return conversation.Response{}, journalEnd(err), false
		}
		req := conversation.Request{
			Model:           rn.cfg.Model,
			System:          rn.cfg.System,
			Tools:           rn.cfg.ToolsDeclared,
			Messages:        rn.messages,
			MaxOutputTokens: rn.maxOutputTokens,
			NoToolUse:       kind == summaryRequest,
			PauseCompacted:  kind == turnRequest && !rn.compactInReply,
			Web:             rn.cfg.WebDeclared,
			Brief:           rn.cfg.Brief,
			Effort:          rn.effortLevels(),
			DropThinking:    rn.dropThinking,
			Measured:        rn.measured,
			Trace:           rn.scope(),
			OnWait:          rn.emitWait,
			OnQueue:         rn.emitQueue,
		}
		purpose := "turn"
		if kind == summaryRequest {
			purpose = "summary"
		}
		rn.streamed = conversation.TextParts{}
		rn.startReading(req)
		resp, err := rn.callModel(purpose, req, func() (conversation.Response, error) { return rn.deps.Provider.Stream(rn.ctx, req, rn.emitText) })
		rn.endReading()
		rn.unread = 0
		if err == nil {
			rn.measured = conversation.Measured{Model: req.Model, Messages: len(req.Messages), Tokens: resp.Usage.Tokens() - resp.Usage.OutputTokens, At: time.Now()}
			rn.effort, rn.effortModel = req.Effort, req.Model
			rn.compactAt = resp.CompactAt
			rn.compactInReply = false
			rn.budget.CountReply()
			if err := rn.countUsage(resp.Usage); err != nil {
				return conversation.Response{}, outputError(err), false
			}
			notices := []string{resp.Notice}
			if resp.EffortResent {
				notices = append(notices, effortResentNotice)
			}
			if kind == turnRequest {
				notices = append(notices, rn.cutWarning(req, resp))
			}
			for _, text := range notices {
				if text == "" {
					continue
				}
				if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: text}); err != nil {
					return conversation.Response{}, outputError(err), false
				}
			}
			return resp, domain.RunEnd{}, true
		}
		var perr *conversation.ProviderError
		isProvider := errors.As(err, &perr)
		if isProvider && perr.Usage != (conversation.Usage{}) {
			if end, ok := rn.countUnjournaled(perr.Usage); !ok {
				return conversation.Response{}, end, false
			}
		}
		if rn.ctx.Err() != nil || errors.Is(err, context.Canceled) || (isProvider && perr.Kind == conversation.ErrorCancelled) {
			return conversation.Response{}, domain.CancelledEnd(), false
		}
		dropped, ended := rn.dropRefusedThinking(err)
		if ended != nil {
			return conversation.Response{}, ended.end, false
		}
		if dropped {
			continue
		}
		if kind == turnRequest && isProvider && perr.ResendableAfterStreamStart() && rn.cfg.ResendInterruptedOnce && !resent {
			resent = true
			rn.trace("resend", "error", err.Error(), "wait_ms", resendBackoff.Milliseconds())
			if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: fmt.Sprintf("%s was interrupted (%v); sending the request once more", rn.answer(), err)}); err != nil {
				return conversation.Response{}, outputError(err), false
			}
			if !rn.wait(resendBackoff) {
				return conversation.Response{}, domain.CancelledEnd(), false
			}
			continue
		}
		return conversation.Response{}, rn.providerEnd(err, perr, resent, req), false
	}
}

func (rn *run) cutWarning(req conversation.Request, resp conversation.Response) string {
	if !rn.cfg.OwnServer || rn.cutTold.Load() {
		return ""
	}
	warning := rn.cut.Cut(rn.deps.Provider.Name(), req, resp, rn.cfg.WaysOn.NewSession)
	if warning != "" {
		rn.cutTold.Store(true)
	}
	return warning
}

func (rn *run) answer() string {
	if rn.forBuilder() {
		return "the builder's response"
	}
	return "the response"
}

func (rn *run) providerEnd(err error, perr *conversation.ProviderError, resent bool, req conversation.Request) domain.RunEnd {
	if perr != nil && perr.DoesNotFit() {
		return rn.contextLimitEnd(err.Error())
	}
	msg := err.Error()
	switch {
	case perr == nil:
	case rn.refusalHint(perr) != "":
		msg += rn.refusalHint(perr)
	case perr.Kind == conversation.ErrorModelUnavailable:
		msg += rn.cfg.WaysOn.OtherModel
	case perr.About("image", badRequest) && conversation.HasImages(req.Messages):
		msg += rn.cfg.WaysOn.RefusedImage
	case maybeToolChange(perr):
		msg += maybeToolChangeHint + rn.cfg.WaysOn.NewSession
	case req.WebNow() && perr.CustomEndpoint && perr.Status == badRequest && perr.Kind == conversation.ErrorInvalidRequest:
		msg += domain.WebGatewayHint
	}
	modelNotFound := perr != nil && (perr.Kind == conversation.ErrorModelUnavailable || perr.Kind == conversation.ErrorNotFound)
	if perr != nil && perr.Kind != conversation.ErrorTimeout && (perr.StreamStarted || resent) {
		return domain.RunEnd{Reason: domain.EndResponseInterrupted, Message: msg, Own: conversation.OwnWords(err), ModelNotFound: modelNotFound}
	}
	return domain.RunEnd{Reason: domain.EndError, Message: msg, Own: conversation.OwnWords(err), Resendable: perr != nil && perr.Unavailable(), ModelNotFound: modelNotFound}
}

func maybeToolChange(perr *conversation.ProviderError) bool {
	return perr.ToolsSwitched && perr.CustomEndpoint && perr.Status == badRequest && perr.Kind == conversation.ErrorInvalidRequest
}

func (rn *run) refusalHint(perr *conversation.ProviderError) string {
	switch perr.Kind {
	case conversation.ErrorAuthentication:
		switch {
		case perr.SignIn || perr.KeyUnread:
			return ""
		case perr.NoKey:
			return rn.cfg.WaysOn.MissingKey
		}
		return rn.cfg.WaysOn.RefusedKey
	case conversation.ErrorBilling:
		if !perr.SignIn {
			return rn.cfg.WaysOn.UnpaidKey
		}
	case conversation.ErrorThinkingRefused:
		return thinkingRefusedHint + rn.cfg.WaysOn.NewSession
	case conversation.ErrorToolChangeRefused:
		return toolChangeHint + rn.cfg.WaysOn.NewSession
	}
	return ""
}

func (rn *run) wait(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-rn.ctx.Done():
		return false
	}
}

func (rn *run) countUsage(u conversation.Usage) error {
	return rn.countUsageOf(domain.Event{Usage: u})
}

func (rn *run) countAside(u conversation.Usage, purpose string) error {
	return rn.countUsageOf(domain.Event{Usage: u, UsagePurpose: purpose, UsageAside: true})
}

func (rn *run) countUsageOf(ev domain.Event) error {
	u := ev.Usage
	rn.budget.AddCost(u)
	ev.Kind, ev.RunCost = domain.EventUsage, rn.budget.Spent()
	if err := rn.emit(ev); err != nil {
		return err
	}
	if hasPriceNotice(u, rn.budget.LimitsCost()) && !rn.priceNoticeShown {
		rn.priceNoticeShown = true
		text := unpricedNotice(u, rn.budget.LimitsCost())
		return rn.emit(domain.Event{Kind: domain.EventNotice, Text: text})
	}
	return nil
}

func (rn *run) tellUnknownSize() error {
	model := rn.cfg.Model
	if rn.cfg.SizeKey == nil || rn.sizeNoticeShown || rn.deps.Provider.ContextWindow(model) > 0 {
		return nil
	}
	rn.sizeNoticeShown = true
	text := conversation.UnknownSize(model, rn.cfg.SizeKey(model), rn.deps.Provider.CompactionTrigger(model))
	return rn.emit(domain.Event{Kind: domain.EventNotice, Text: text})
}

func (rn *run) countUnjournaled(u conversation.Usage) (domain.RunEnd, bool) {
	if err := rn.recordUsage(u); err != nil {
		return journalEnd(err), false
	}
	if err := rn.countUsage(u); err != nil {
		return outputError(err), false
	}
	return domain.RunEnd{}, true
}

func (rn *run) recordUsage(u conversation.Usage) error {
	return rn.record(session.Entry{Type: session.RecordUsage, Usage: u})
}

func (rn *run) limitEnd(kind domain.LimitKind) domain.RunEnd {
	return domain.RunEnd{Reason: domain.EndLimit, Limit: kind, Message: rn.budget.Describe(kind)}
}

func (r *Runner) emit(ev domain.Event) error {
	return r.deps.Sink.Emit(ev)
}

func (rn *run) startReading(req conversation.Request) {
	if rn.cfg.OwnServer {
		rn.unread = domain.UnreadTokens(req)
		rn.readingSince(time.Now())
	}
}

func (rn *run) readingSince(sent time.Time) {
	if rn.textErr == nil && rn.unread > 0 {
		rn.reading = true
		rn.textErr = rn.emit(domain.Event{Kind: domain.EventReading, Reading: domain.Reading{Tokens: rn.unread, Since: sent}})
	}
}

func (rn *run) emitQueue(waits bool) {
	if !waits {
		rn.endReading()
		rn.readingSince(time.Now())
		return
	}
	if rn.textErr == nil {
		rn.reading = true
		rn.textErr = rn.emit(domain.Event{Kind: domain.EventReading, Reading: domain.Reading{Queued: true, Since: time.Now()}})
	}
}

func (rn *run) endReading() {
	if rn.textErr == nil && rn.reading {
		rn.textErr = rn.emit(domain.Event{Kind: domain.EventReading})
	}
	rn.reading = false
}

func (rn *run) emitText(d conversation.TextDelta) {
	rn.endReading()
	if rn.textErr != nil {
		return
	}
	if d.Begun {
		if rn.cfg.AnswerBegun != nil {
			rn.cfg.AnswerBegun()
		}
		return
	}
	if d.Apart {
		rn.streamed.Apart()
		return
	}
	if d.Discard || d.Web.Kind != 0 {
		rn.streamed = conversation.TextParts{}
	}
	if d.Web.Kind != 0 {
		rn.worked.Store(true)
		rn.textErr = rn.deps.Sink.Emit(domain.Event{Kind: domain.EventWeb, Web: domain.HideKeysInWebCall(d.Web, rn.cfg.HiddenKeys())})
		return
	}
	rn.textErr = rn.deps.Sink.Emit(domain.Event{Kind: domain.EventTextDelta, Text: rn.streamed.Next(d.Text), Discard: d.Discard, Broken: d.Broken})
}

func (rn *run) emitWait(w conversation.Wait) {
	rn.readingSince(time.Now().Add(w.For))
	if rn.textErr == nil && domain.ShowsWait(w) {
		rn.textErr = rn.deps.Sink.Emit(domain.Event{Kind: domain.EventWaiting, Wait: w})
	}
}

func outputError(err error) domain.RunEnd {
	return domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("writing output: %v", err)}
}

func withDetail(msg, detail string) string {
	if detail == "" {
		return msg
	}
	return msg + ": " + detail
}

func hasPriceNotice(u conversation.Usage, limited bool) bool {
	return u.UnpricedModel != "" && (limited || !u.CostUnknown)
}

func unpricedNotice(u conversation.Usage, limited bool) string {
	if u.CostUnknown {
		return fmt.Sprintf("Zest doesn't know what the model %q costs, so its cost isn't counted, and the spending limit can't stop it", u.UnpricedModel)
	}
	estimate := fmt.Sprintf("the price of the model %q isn't available, so its cost is an estimate, counted at the price of a middle model of its provider", u.UnpricedModel)
	if limited {
		estimate += "; the spending limit is an estimate too"
	}
	return estimate
}
