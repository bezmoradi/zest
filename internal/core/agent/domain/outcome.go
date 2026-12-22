package domain

import (
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const HiddenKey = "[Zest's API key, hidden]"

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
	Status       OutcomeStatus
	NotRun       NotRunReason
	ExitCode     int
	HasExitCode  bool
	Signal       string
	Truncated    bool
	Content      string
	IsError      bool
	NeverStarted bool
	Images       []conversation.Image
	Summary      string
	SavedNote    string
	Instructions InstructionsSent
	Hidden       int
	Raw          *RawResult
	Extension    *ExtensionRun
	Report       *HandoffReport
}

func (o Outcome) Reason() string {
	if o.Summary != "" && strings.Contains(o.Content, o.Summary) {
		return o.Summary
	}
	return o.Content
}

func (o Outcome) WithoutKeys(keys []string) Outcome {
	o.Content = HideKeys(o.Content, keys)
	o.Summary = HideKeys(o.Summary, keys)
	o.Instructions.Block = HideKeysInProse(o.Instructions.Block, keys)
	o.Images = slices.Clone(o.Images)
	for i := range o.Images {
		o.Images[i].Name = HideKeysInProse(o.Images[i].Name, keys)
	}
	return o
}

func (o Outcome) WithSavedNote() Outcome {
	if o.SavedNote != "" {
		o.Content += "\n" + o.SavedNote
		o.SavedNote = ""
	}
	return o
}

func IsStreamHeader(line, label string) bool {
	if line == label+":" || line == label+": empty" {
		return true
	}
	return strings.HasPrefix(line, label+" (truncated: ") && strings.HasSuffix(line, "):")
}
