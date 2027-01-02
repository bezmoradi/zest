package domain

import (
	"slices"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type OutcomeStatus int

const (
	StatusCompleted OutcomeStatus = iota + 1
	StatusRejected
	StatusFailed
	StatusTimedOut
	StatusCancelled
	StatusNotRun
)

type NotRunReason string

const (
	NotRunLimit       NotRunReason = "limit"
	NotRunCancelled   NotRunReason = "cancelled"
	NotRunDenied      NotRunReason = "denied"
	NotRunNoChannel   NotRunReason = "no-approval-channel"
	NotRunInterrupted NotRunReason = "interrupted"
)

type Outcome struct {
	Status         OutcomeStatus
	NotRun         NotRunReason
	TimedOutAfter  time.Duration
	TimeoutSetting string
	ExitCode       int
	HasExitCode    bool
	Signal         string
	Truncated      bool
	OutputLines    int
	Content        string
	WithoutID      string
	IsError        bool
	NeverStarted   bool
	Correctable    bool
	MayHaveRun     bool
	Images         []conversation.Image
	Summary        string
	SavedNote      string
	SavedPath      string
	Appended       string
	Instructions   InstructionsSent
	Hidden         int
	Raw            *RawResult
	Extension      *ExtensionRun
	Report         *HandoffReport
	Started        bool
	Took           time.Duration
	Cost           conversation.Spent
	SinceEdit      func() string
}

func (o Outcome) TimedOut() string {
	if o.TimedOutAfter == 0 {
		return "timed out"
	}
	return "timed out after " + FormatDuration(o.TimedOutAfter) + ", the limit in " + o.TimeoutSetting
}

func (o Outcome) Reason() string {
	if o.Summary != "" && strings.Contains(o.Content, o.Summary) {
		return o.Summary
	}
	return o.OwnContent()
}

func (o Outcome) WithoutKeys(keys []string) Outcome {
	inText := keys
	if o.Status == StatusRejected || o.Status == StatusNotRun {
		inText = KeysInProse(keys)
	}
	o.Content = HideKeys(o.Content, inText)
	o.Summary = HideKeys(o.Summary, inText)
	o.Appended = HideKeys(o.Appended, inText)
	o.Instructions.Block = HideKeysInProse(o.Instructions.Block, keys)
	o.Images = slices.Clone(o.Images)
	for i := range o.Images {
		o.Images[i].Name = HideKeysInProse(o.Images[i].Name, keys)
	}
	return o
}

func (o Outcome) WithSavedNote() Outcome {
	if o.SavedNote != "" {
		o = o.Append("\n" + o.SavedNote)
		o.SavedNote = ""
	}
	return o
}

func (o Outcome) Append(note string) Outcome {
	o.Content += note
	o.Appended += note
	return o
}

func (o Outcome) OwnContent() string {
	return strings.TrimSuffix(o.Content, o.Appended)
}

func IsStreamHeader(line, label string) bool {
	if line == label+":" || line == label+": empty" {
		return true
	}
	return strings.HasPrefix(line, label+" (truncated: ") && strings.HasSuffix(line, "):")
}
