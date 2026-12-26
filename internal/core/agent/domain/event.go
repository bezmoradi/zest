package domain

import (
	"strings"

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
	EventReview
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

type NoticePart struct {
	Text    string
	Command bool
}

func NoticeText(parts []NoticePart) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

type Event struct {
	Kind            EventKind
	ParentCallID    string
	Session         SessionInfo
	Text            string
	Notice          []NoticePart
	Discard         bool
	Broken          bool
	CallID          string
	Action          permission.Action
	Decision        permission.Decision
	Outcome         Outcome
	Usage           conversation.Usage
	RunCostMicroUSD int64
	UsagePurpose    string
	UsageAside      bool
	End             RunEnd
	Hook            HookRun
	Skill           string
	Seq             int64
	Steer           bool
	Continue        OutputLimitContinue
	Review          ReviewProgress
	Recovery        RecoveredCall
	Web             conversation.WebCall
	Extension       ExtensionRun
	Door            DoorLine
	DoorUse         DoorUse
	Wait            conversation.Wait
}
