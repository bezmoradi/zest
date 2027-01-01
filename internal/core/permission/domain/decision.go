package domain

import (
	"errors"
	"slices"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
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
	SourceZestFolders   Source = "zest-folders"
	SourceOwnShell      Source = "own-shell"
	SourceOwnNotes      Source = "own-notes"
	SourceQuestion      Source = "question"
	SourceSession       Source = "session-grant"
	SourceBuilder       Source = "builder"
	SourceExtension     Source = "extension"
	SourceExtensionTool Source = "extension-tool"
	SourceExtensionExec Source = "extension-exec"
	SourceReview        Source = "review"
)

const IsolatedDetail = "commands run in a container under `--isolate`"

type Decision struct {
	Allowed      bool
	Source       Source
	Detail       string
	HardenGit    bool
	Reason       string
	Prompted     bool
	Notice       string
	Asked        asks.Kind
	HookQuestion string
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
	OldChat              string
	OutcomeUnknownRepeat bool
	SealedOff            bool
	ToolChange           ToolChange
	Autopilot            bool
	Shell                Survey
	Offer                Offer
	Notice               string
	Reason               string
	Later                func() []ApprovalRequest
	Batch                []ApprovalRequest
	Review               ReviewAccess
	Agent                string
	Asks                 func(on bool)
	Extension            string
	AsksAboutSecrets     bool
	OverLimit            string
	Warnings             []string
	HookAsks             []string
}

func (r ApprovalRequest) MustAsk() bool {
	return r.OutcomeUnknownRepeat || r.ToolChange != ToolUnchanged
}

func (r ApprovalRequest) SandboxMayAllow() bool {
	return r.Action.Kind == ActionCommand && r.Extension == "" && len(r.HookAsks) == 0 && !r.MustAsk()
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
	ChoiceStopAsking
)

type Answer struct {
	Choice Choice
	Entry  Entry
}
