package domain

import "errors"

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
	Batch                []ApprovalRequest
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
