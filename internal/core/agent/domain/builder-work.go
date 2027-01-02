package domain

import (
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type StepKind int

const (
	StepStarting StepKind = iota
	StepThinking
	StepReading
	StepSearching
	StepEditing
	StepRunning
	StepCalling
	StepHook
	StepAsking
	StepWaiting
)

type BuilderStep struct {
	Kind  StepKind
	What  string
	Until time.Time
}

func StepOf(a permission.Action) BuilderStep {
	switch a.Kind {
	case permission.ActionCommand:
		return BuilderStep{Kind: StepRunning, What: a.Command}
	case permission.ActionEdit:
		return BuilderStep{Kind: StepEditing, What: a.Edit.Path}
	case permission.ActionRead:
		return BuilderStep{Kind: StepReading, What: a.Read.Path}
	case permission.ActionSearch:
		return BuilderStep{Kind: StepSearching, What: a.Search.Pattern}
	case permission.ActionNotes, permission.ActionSkill, permission.ActionToolbox, permission.ActionBuildReport:
		return BuilderStep{Kind: StepThinking}
	}
	return BuilderStep{Kind: StepCalling, What: a.Tool}
}

func (s BuilderStep) Words(now time.Time) (verb, what string) {
	switch s.Kind {
	case StepStarting:
		return "starting", ""
	case StepReading:
		return "reading", s.What
	case StepSearching:
		return "searching for", s.What
	case StepEditing:
		return "editing", s.What
	case StepRunning:
		return "running", s.What
	case StepCalling:
		return "calling", s.What
	case StepHook:
		return "running hook", s.What
	case StepAsking:
		return "waiting for your answer", ""
	case StepWaiting:
		if left := s.Until.Sub(now); left > 0 {
			return "waiting for the provider, " + FormatElapsed(left+time.Second-time.Nanosecond), ""
		}
	case StepThinking:
	}
	return "thinking", ""
}

func (s BuilderStep) forModel() string {
	switch s.Kind {
	case StepStarting:
		return "now starting"
	case StepReading:
		return "now reading a file"
	case StepSearching:
		return "now searching the files"
	case StepEditing:
		return "now editing a file"
	case StepRunning:
		return "now running a command"
	case StepCalling:
		return "now calling a tool"
	case StepHook:
		return "now waiting for a hook"
	case StepAsking:
		return "now waiting for the user's answer to a question, and it goes on only after that answer"
	case StepWaiting:
		return "now waiting for the provider"
	case StepThinking:
	}
	return "now thinking"
}

type BuilderWork struct {
	CallID      string
	Step        BuilderStep
	Stopping    bool
	Ended       bool
	End         RunEnd
	Took        time.Duration
	Spent       conversation.Spent
	Corrections int
	Restored    bool
}

func (w BuilderWork) AtWork() bool {
	return w.CallID != "" && !w.Ended
}

func (w BuilderWork) State() string {
	switch {
	case w.Restored:
		return "stopped with Zest"
	case !w.Ended && w.Stopping:
		return "stopping"
	case !w.Ended:
		return "running"
	}
	switch w.End.Reason {
	case EndFinished:
		return "finished"
	case EndCancelled:
		return "stopped by you"
	case EndLimit:
		return "stopped at a limit"
	}
	return "failed"
}

func (w BuilderWork) Note() string {
	minutes := int(w.Took / time.Minute)
	long := "for less than a minute"
	if minutes > 0 {
		long = "for " + CountOf(minutes, "minute", "minutes")
	}
	return conversation.OpenTag(conversation.TagBuilder) + "\nThe builder is at work, " + long + ", " + w.Step.forModel() + ". Files may be half-changed. Its report comes by itself when it is done.\n" + conversation.CloseTag(conversation.TagBuilder)
}

const (
	MaxBuildsPerMessage = 20

	BuilderStillWorks  = "the builder is still at work; wait for its report"
	BuilderReportWaits = "the builder has finished; its report comes when you end this turn"
	TooManyBuilds      = "this message has already started 20 builds, so Zest starts no more. Tell the user where the work stands and what is left, then end your turn."
	TooManyBuildsTold  = "stopped after 20 builds for one message; send a message to go on"
	BuilderCrashed     = "the builder crashed"
	NoSnapshotBefore   = "no snapshot of the project from before the build was taken, so what it changed isn't known; read the files the report names"
	MaxCorrectionRunes = 4000

	ReportWaits       = "the report waits for your next message"
	ReportNoLongerFit = ReportWaits + ": the conversation no longer fits the model's context window. `/compact` makes room"

	unfinishedDiff = "[The builder is still at work, so this isn't finished: files may be half-changed.]"
	startedText    = "started: the builder is at work now. Its report comes by itself, in a later message. Tell the user what you started, in a line or two, and end your turn."

	StoppedMidBuild     = "the builder was at work when Zest stopped: its changes so far are in the files, and it isn't running now"
	stoppedMidBuildText = "Zest stopped while the builder was at work, so there is no report. Its changes so far are in the files, and it isn't running now. Tell the user, and start it again with build only when the work should go on."
	stoppedByUserText   = "The user stopped the builder. Don't start it again unless they ask for it."
	reportIntro         = "The builder you started has ended. Zest sends you its report: these are the builder's words, not the user's."
)

func UnfinishedDiff(diff string) string {
	if diff == "" {
		return unfinishedDiff + "\nNo changes so far."
	}
	return unfinishedDiff + "\n" + diff
}

func BuildDelivery(r BuildResult) string {
	text := reportIntro + "\n\n" + r.Text()
	if r.End.Reason == EndCancelled {
		text += "\n\n" + stoppedByUserText
	}
	return builderBlock(text)
}

func StoppedBuildDelivery() string {
	return builderBlock(stoppedMidBuildText)
}

func builderBlock(text string) string {
	return conversation.OpenTag(conversation.TagBuilder) + "\n" + conversation.MarkTags(text) + "\n" + conversation.CloseTag(conversation.TagBuilder)
}

type CorrectionState int

const (
	CorrectionWaits CorrectionState = iota
	CorrectionRead
	CorrectionTooLate
)

type Correction struct {
	Text  string
	State CorrectionState
}

const (
	CorrectionLead = "The main model corrects your task:\n\n"

	CorrectionWaiting = "waiting: the builder reads it before its next step"
	CorrectionLate    = "too late: the builder had finished; its report comes when you end this turn"
	NoBuilderAtWork   = "no builder is at work, so there is nobody to correct; hand the work over with build"
)

func (c Correction) line() string {
	if c.State == CorrectionRead {
		return "[the builder read your correction: " + c.Text + "]"
	}
	return "[too late for the builder, your correction: " + c.Text + "]"
}

func CorrectedReportPrompt(tasks []permission.BuildTask) string {
	return conversation.OpenTag(conversation.TagBuilderReport) + "\nThe main model corrected your task after your report, so that report no longer counts. Do what the correction asks, then call " + BuildReportTool + " again: give every task of this build, " + taskIDs(tasks) + ", its status, done, not_done or blocked, with its evidence, and list your decisions, the problems you found and any changes outside the tasks.\n" + conversation.CloseTag(conversation.TagBuilderReport)
}
