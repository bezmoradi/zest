package domain

import (
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type RecordType string

const (
	RecordUserMessage      RecordType = "user_message"
	RecordAssistantMessage RecordType = "assistant_message"
	RecordToolRequested    RecordType = "tool_requested"
	RecordToolRejected     RecordType = "tool_rejected"
	RecordApprovalResolved RecordType = "approval_resolved"
	RecordToolStarted      RecordType = "tool_started"
	RecordToolLaunched     RecordType = "tool_launched"
	RecordToolCompleted    RecordType = "tool_completed"
	RecordNotRun           RecordType = "not_run"
	RecordRunCompleted     RecordType = "run_completed"
	RecordRunFailed        RecordType = "run_failed"
	RecordRunCancelled     RecordType = "run_cancelled"
	RecordRecovery         RecordType = "recovery"
	RecordConfigSnapshot   RecordType = "config_snapshot"
)

const ActionCommand = "command"

type Entry struct {
	Seq      int64
	ID       string
	ParentID string
	Time     time.Time
	RunID    string
	Type     RecordType

	Text      string
	Assistant Assistant
	CallID    string
	Tool      string
	Action    Action
	Approval  Approval
	Launch    Launch
	Result    Result
	End       RunEnd
	Recovery  Recovery
	Config    []Setting
}

type Assistant struct {
	Message conversation.Message
	Stop    conversation.StopReason
	Usage   conversation.Usage
	Kept    bool
	Discard DiscardReason
}

type DiscardReason string

const (
	DiscardOutputLimit    DiscardReason = "output_limit"
	DiscardRefused        DiscardReason = "refused"
	DiscardContextLimit   DiscardReason = "context_limit"
	DiscardUnexpectedStop DiscardReason = "unexpected_stop"
	DiscardRepeatedCallID DiscardReason = "repeated_call_id"
)

type Action struct {
	Kind    string
	Tool    string
	Command string
}

type Approval struct {
	Allowed bool
	Source  string
	Detail  string
}

type Launch struct {
	PGID      int
	StartTime time.Time
}

type ResultStatus string

const (
	ResultCompleted      ResultStatus = "completed"
	ResultRejected       ResultStatus = "rejected"
	ResultFailed         ResultStatus = "failed"
	ResultTimedOut       ResultStatus = "timed_out"
	ResultCancelled      ResultStatus = "cancelled"
	ResultNotRun         ResultStatus = "not_run"
	ResultOutcomeUnknown ResultStatus = "outcome_unknown"
)

type Result struct {
	Status      ResultStatus
	NotRun      string
	ExitCode    int
	HasExitCode bool
	Truncated   bool
	Content     string
	IsError     bool
}

type RunEnd struct {
	Reason   string
	Limit    string
	ExitCode int
	Message  string
}

type CallState string

const (
	StateNone             CallState = "none"
	StateToolRequested    CallState = "tool_requested"
	StateApprovalResolved CallState = "approval_resolved"
	StateToolStarted      CallState = "tool_started"
	StateToolLaunched     CallState = "tool_launched"
)

type Recovery struct {
	State     CallState
	Pending   bool
	Result    Result
	Launch    Launch
	Identity  string
	DecidedBy string
	Choice    RecoveryChoice
}

type RecoveryChoice string

const (
	ChoiceNone      RecoveryChoice = ""
	ChoiceWait      RecoveryChoice = "wait"
	ChoiceTerminate RecoveryChoice = "terminate"
	ChoiceCarryOn   RecoveryChoice = "carry_on"
)

type Setting struct {
	Name  string
	Value string
}

func (e Entry) ResultRecord() bool {
	switch e.Type {
	case RecordToolRejected, RecordNotRun, RecordToolCompleted:
		return true
	case RecordRecovery:
		return !e.Recovery.Pending
	}
	return false
}

func (r Result) ToolResult(callID string) conversation.ToolResult {
	return conversation.ToolResult{CallID: callID, Content: r.Content, IsError: r.IsError}
}
