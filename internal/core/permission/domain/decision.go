package domain

import (
	"errors"
	"slices"
)

var (
	ErrNoChannel       = errors.New("no approval channel: no terminal, and autopilot is off")
	ErrInBackground    = errors.New("zest can't ask from the terminal's background")
	ErrPromptCancelled = errors.New("approval prompt cancelled")
)

type Source string

const (
	SourceUser          Source = "user"
	SourceAllowlist     Source = "allowlist"
	SourceAutopilot     Source = "autopilot"
	SourceNoChannel     Source = "no-approval-channel"
	SourceCancelled     Source = "cancelled"
	SourceIsolated      Source = "isolated"
	SourceReadOnly      Source = "read-only"
	SourceHook          Source = "hook"
	SourceInsideRead    Source = "inside-project"
	SourceDenyRule      Source = "deny-rule"
	SourceSavedOutput   Source = "saved-output"
	SourceOwnShell      Source = "own-shell"
	SourceOwnNotes      Source = "own-notes"
	SourceSession       Source = "session-grant"
	SourceBuilder       Source = "builder"
	SourceExtension     Source = "extension"
	SourceExtensionTool Source = "extension-tool"
	SourceExtensionExec Source = "extension-exec"
)

type Decision struct {
	Allowed   bool
	Source    Source
	Detail    string
	HardenGit bool
	Reason    string
	Prompted  bool
	Notice    string
}

func (r ApprovalRequest) RunsIn() string {
	if r.Action.Dir != "" {
		return r.Action.Dir
	}
	return r.SessionRoot
}

type ApprovalRequest struct {
	CallID               string
	Reply                string
	Action               Action
	SessionRoot          string
	SavedOutput          string
	OutcomeUnknownRepeat bool
	ToolChanged          bool
	Autopilot            bool
	Shell                Survey
	Offer                Offer
	Notice               string
	Reason               string
	Later                func() []ApprovalRequest
	Batch                []ApprovalRequest
	Asker                string
	Agent                string
	Extension            string
	ModelDriven          bool
	OverLimit            string
	Warnings             []string
	Waiting              func() int
}

func (r ApprovalRequest) MustAsk() bool {
	return r.OutcomeUnknownRepeat || r.ToolChanged
}

func (r ApprovalRequest) Who() string {
	if r.Asker != "" {
		return r.Asker
	}
	return r.Agent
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
	ChoiceAllowBatch
	ChoiceDenyBatch
	ChoiceAllowSession
)

type Answer struct {
	Choice Choice
	Entry  Entry
}
