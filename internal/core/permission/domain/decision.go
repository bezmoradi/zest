package domain

import (
	"errors"
	"slices"
)

var (
	ErrNoChannel       = errors.New("no approval channel: no terminal and no --yes")
	ErrPromptCancelled = errors.New("approval prompt cancelled")
)

type Source string

const (
	SourceUser        Source = "user"
	SourceAllowlist   Source = "allowlist"
	SourceAcceptEdits Source = "accept-edits"
	SourceYesFlag     Source = "yes-flag"
	SourceNoChannel   Source = "no-approval-channel"
	SourceCancelled   Source = "cancelled"
	SourceIsolated    Source = "isolated"
	SourceReadOnly    Source = "read-only"
	SourceHook        Source = "hook"
	SourceInsideRead  Source = "inside-project"
	SourceDenyRule    Source = "deny-rule"
	SourceSavedOutput Source = "saved-output"
	SourceOwnShell    Source = "own-shell"
)

type Decision struct {
	Allowed   bool
	Source    Source
	Detail    string
	HardenGit bool
}

type ApprovalRequest struct {
	CallID               string
	Action               Action
	SessionRoot          string
	SavedOutput          string
	OutcomeUnknownRepeat bool
	EditMode             EditMode
	Shell                Classification
	Offer                Offer
	Notice               string
	Later                func() []ApprovalRequest
	Batch                []ApprovalRequest
}

func (r *ApprovalRequest) DropLater(drop func(ApprovalRequest) bool) {
	later := r.Later
	if later == nil {
		return
	}
	r.Later = func() []ApprovalRequest {
		return slices.DeleteFunc(later(), drop)
	}
}

type Choice int

const (
	ChoiceAllowOnce Choice = iota + 1
	ChoiceDeny
	ChoiceAlwaysAllow
	ChoiceAcceptEdits
	ChoiceAllowBatch
	ChoiceDenyBatch
)

type Answer struct {
	Choice Choice
	Entry  Entry
}
