package domain

import (
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type EventKind int

const (
	EventSessionStarted EventKind = iota + 1
	EventUserMessage
	EventTextDelta
	EventAssistantText
	EventActionRequested
	EventDecision
	EventActionResult
	EventUsage
	EventNotice
	EventRunEnd
	EventHookRun
	EventOutputLimitContinue
	EventPanel
	EventRecovery
	EventWeb
	EventExtensionRun
	EventHookStarted
	EventDoorLine
	EventExtensionIO
	EventActionRefused
	EventFirstSnapshotAwaited
	EventFirstSnapshotTaken
	EventWaiting
	EventReading
	EventHelpersWaiting
	EventBuildEnded
	EventCorrection
)

type RecoveryStatus int

const (
	RecoveryCompleted RecoveryStatus = iota + 1
	RecoveryNotRun
	RecoveryOutcomeUnknown
	RecoveryStillRunning
)

type RecoveredCall struct {
	CallID       string
	ParentCallID string
	Status       RecoveryStatus
	NotRun       string
	PGID         int
}

type SessionInfo struct {
	ID           string
	Model        string
	Provider     string
	Root         string
	ZestVersion  string
	ShellPath    string
	ShellVersion string
	ReadOnly     bool
}

type Event struct {
	Kind         EventKind
	ParentCallID string
	Session      SessionInfo
	Text         string
	Own          []string
	Discard      bool
	Reading      Reading
	HelpersLeft  int
	Broken       bool
	CallID       string
	Action       permission.Action
	Decision     permission.Decision
	Outcome      Outcome
	Usage        conversation.Usage
	RunCost      conversation.Spent
	UsagePurpose string
	UsageAside   bool
	End          RunEnd
	Hook         HookRun
	Skill        string
	Seq          int64
	Steer        bool
	Images       int
	Continue     OutputLimitContinue
	Panel        PanelProgress
	Recovery     RecoveredCall
	Web          conversation.WebCall
	Extension    ExtensionRun
	Door         DoorLine
	DoorUse      DoorUse
	Wait         conversation.Wait
	Build        BuildResult
	Work         BuilderWork
}
