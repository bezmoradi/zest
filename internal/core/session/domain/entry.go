package domain

import (
	"slices"
	"strings"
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
	RecordEditWriting      RecordType = "edit_writing"
	RecordToolCompleted    RecordType = "tool_completed"
	RecordNotRun           RecordType = "not_run"
	RecordRunCompleted     RecordType = "run_completed"
	RecordRunFailed        RecordType = "run_failed"
	RecordRunCancelled     RecordType = "run_cancelled"
	RecordRecovery         RecordType = "recovery"
	RecordConfigSnapshot   RecordType = "config_snapshot"
	RecordCompaction       RecordType = "compaction"
	RecordPolicyChanged    RecordType = "policy_changed"
	RecordModelChanged     RecordType = "model_changed"
	RecordHookRun          RecordType = "hook_run"
)

const (
	RecordOutputLimitContinue RecordType = "output_limit_continue"
	RecordLimitSummary        RecordType = "limit_summary"
	RecordUsage               RecordType = "usage"
	RecordHookStarted         RecordType = "hook_started"
	RecordReview              RecordType = "review"
	RecordAgent               RecordType = "agent"
	RecordUserCommand         RecordType = "user_command"
	RecordReadOnlyChanged     RecordType = "read_only_changed"
	RecordBuilderChanged      RecordType = "builder_changed"
	RecordUndo                RecordType = "undo"
	RecordBackgroundEnded     RecordType = "background_ended"
	RecordForked              RecordType = "forked"
	RecordSnapshotBefore      RecordType = "snapshot_before"
	RecordSnapshotAfter       RecordType = "snapshot_after"
	RecordExtensionRun        RecordType = "extension_run"
	RecordExtensionIO         RecordType = "extension_io"
	RecordBuilderStarted      RecordType = "builder_started"
	RecordThinkingDropped     RecordType = "thinking_dropped"
	RecordEffort              RecordType = "effort"
	RecordRequestFailed       RecordType = "request_failed"
	RecordBuildEnded          RecordType = "build_ended"
)

const (
	ActionCommand      = "command"
	ActionEdit         = "edit"
	ActionSkill        = "skill"
	ActionMCP          = "mcp"
	ActionRead         = "read"
	ActionSearch       = "search"
	ActionExplore      = "explore"
	ActionShell        = "shell"
	ActionNotes        = "notes"
	ActionToolbox      = "toolbox"
	ActionBuild        = "build"
	ActionBuildDiff    = "build_diff"
	ActionBuildReport  = "build_report"
	ActionBuildMessage = "build_message"
	ActionExtension    = "extension"
	ActionQuestion     = "question"
)

const ShellStop = "stop"

const (
	HelperFollowUp = "follow_up"
	HelperClose    = "close"
)

type Entry struct {
	Seq      int64
	ID       string
	ParentID string
	Time     time.Time
	RunID    string
	Type     RecordType

	Text         string
	Typed        string
	ByUser       []string
	Note         string
	FromZest     bool
	Date         string
	Mode         conversation.Mode
	Web          conversation.WebSwitch
	ShellEnded   bool
	Effort       string
	Images       []conversation.Image
	Assistant    Assistant
	CallID       string
	ParentCallID string
	Tool         string
	Action       Action
	Approval     Approval
	Launch       Launch
	Hashes       EditHashes
	Result       Result
	End          RunEnd
	Recovery     Recovery
	Config       []Setting
	Policy       Policy
	Hook         HookRecord
	Usage        conversation.Usage
	Review       Review
	AgentRun     AgentRun
	OwnCommand   OwnCommand
	Snapshot     string
	Repository   string
	NothingRan   bool
	Continues    string
	Delivers     string
	Corrections  []Correction
	Undo         UndoRecord
	Extension    ExtensionRecord
	Door         DoorRecord
	Failed       FailedRequest

	Model    string
	ReadOnly bool
	Builder  bool
	Agent    string
	System   string
	Tools    []conversation.ToolSpec

	ToolChanges conversation.ToolChanges
	Guide       conversation.GuideSent
}

const (
	AgentBuilder = "builder"
	AgentOfUser  = "agent"
)

type Assistant struct {
	Message   conversation.Message
	LeftOut   int
	StillSent bool
	Stop      conversation.StopReason
	Usage     conversation.Usage
	Kept      bool
	Discard   DiscardReason
	Web       []conversation.WebCall
}

type DiscardReason string

const (
	DiscardOutputLimit    DiscardReason = "output_limit"
	DiscardRefused        DiscardReason = "refused"
	DiscardContextLimit   DiscardReason = "context_limit"
	DiscardUnexpectedStop DiscardReason = "unexpected_stop"
	DiscardRepeatedCallID DiscardReason = "repeated_call_id"
	DiscardCompaction     DiscardReason = "compaction_failed"
)

type Action struct {
	Kind        string
	Tool        string
	Command     string
	Path        string
	Location    string
	Create      bool
	OldText     string
	NewText     string
	Skill       string
	File        string
	Server      string
	Name        string
	Args        string
	Pattern     string
	Question    string
	Choices     []QuestionChoice
	Tasks       []HandoffTask
	Fresh       bool
	Helper      string
	Background  bool
	Operation   string
	ShellID     string
	WaitSeconds int
	Offset      int
	Limit       int
}

type QuestionChoice struct {
	Text   string
	Detail string
}

type HandoffTask struct {
	ID       string
	Task     string
	DoneWhen string
}

type Review struct {
	Outcome string
	Path    string
	Focus   string
}

type AgentRun struct {
	Name    string
	Task    string
	Outcome string
}

type OwnCommand struct {
	Command string
	Result  Result
}

type EditHashes struct {
	Before string
	After  string
}

type Approval struct {
	Allowed bool
	Source  string
	Detail  string
	Reason  string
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

func (s ResultStatus) Words() string {
	return strings.ReplaceAll(string(s), "_", " ")
}

type Result struct {
	Status       ResultStatus
	NotRun       string
	ExitCode     int
	HasExitCode  bool
	Truncated    bool
	Content      string
	IsError      bool
	Images       []conversation.Image
	Instructions InstructionsSent
	Report       *BuildReport
	Started      bool
}

type Correction struct {
	Text string
	Read bool
}

type BuildReport struct {
	Outcome          string
	Received         bool
	SentBack         bool
	Unchanged        bool
	ChangedCount     int
	ChangedFiles     []ChangedFile
	EditedOutside    []string
	CallsAfterReport int
	Tasks            []ReportedTask
	Missing          []string
	Unknown          []string
	Repeated         []string
	NoEvidence       []string
	Decisions        []string
	Found            []string
	OutsideChanges   []string
}

type ReportedTask struct {
	ID       string
	Status   string
	Evidence string
}

type InstructionsSent struct {
	Folders []string
	Files   []InstructionFile
	Block   string
}

type InstructionFile struct {
	Path  string
	Bytes int
}

type FailedRequest struct {
	RequestID string
	Kind      string
	Status    int
	Message   string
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
	StateEditWriting      CallState = "edit_writing"
)

type Recovery struct {
	State     CallState
	Pending   bool
	Result    Result
	Launch    Launch
	Identity  string
	DecidedBy string
	Choice    RecoveryChoice

	Changed        []string
	ChangedUnknown string
}

type RecoveryChoice string

const (
	ChoiceNone      RecoveryChoice = ""
	ChoiceWait      RecoveryChoice = "wait"
	ChoiceTerminate RecoveryChoice = "terminate"
	ChoiceCarryOn   RecoveryChoice = "carry_on"
)

type Policy struct {
	Trigger            string
	Allowlist          []AllowEntry
	Added              AllowEntry
	MCPTools           []string
	AddedMCPTool       string
	ExtensionTools     []string
	AddedExtensionTool string
	Autopilot          bool
	AskKinds           []string
}

func (p Policy) SameRules(other Policy) bool {
	return p.Autopilot == other.Autopilot && slices.Equal(p.AskKinds, other.AskKinds) && slices.Equal(p.MCPTools, other.MCPTools) && slices.Equal(p.ExtensionTools, other.ExtensionTools) &&
		slices.EqualFunc(p.Allowlist, other.Allowlist, func(a, b AllowEntry) bool {
			return a.Prefix == b.Prefix && slices.Equal(a.Words, b.Words)
		})
}

type AllowEntry struct {
	Words  []string
	Prefix bool
}

const (
	HookStatusPassed     = "passed"
	HookStatusFailed     = "failed"
	HookStatusTimedOut   = "timed_out"
	HookStatusNotStarted = "not_started"
	HookStatusKilled     = "killed"
	HookStatusCancelled  = "cancelled"
	HookStatusAsked      = "asked"
)

type HookRecord struct {
	Event       string
	Command     []string
	Status      string
	ExitCode    int
	HasExitCode bool
	Truncated   bool
	Output      string
}

var (
	ExtensionRunKinds    = []string{"output_filter", "command_check", "edit_check", "tool"}
	ExtensionRunStatuses = []string{"passed", "warned", "blocked", "kept", "replaced", "failed"}
)

const ExtensionRunFailed = "failed"

type ExtensionRecord struct {
	Entry      string
	SHA256     string
	Kind       string
	Status     string
	Reason     string
	Detail     string
	Message    string
	DurationMS int64
	InBytes    int64
	OutBytes   int64
	Original   string
}

var (
	DoorRecordDoors  = []string{"exec", "http", "files.read", "files.write", "net.connect", "net.listen", "state", "model", "user"}
	DoorUserOps      = []string{"show", "ask"}
	DoorNetOps       = []string{"connect", "listen", "accept"}
	DoorNetEnded     = []string{"closed", "peer_closed", "timed_out", "error", "request_end"}
	DoorRecordErrors = []string{"bad_request", "too_large", "timed_out", "cancelled", "denied", "read_only", "limit", "failed", "nospc", "no_user"}
)

type DoorRecord struct {
	Entry         string
	Kind          string
	Door          string
	Error         string
	Message       string
	Argv          []string
	Dir           string
	Stdin         string
	ExitCode      int
	Ran           bool
	Decision      string
	Method        string
	URL           string
	Status        int
	SentBytes     int64
	ReceivedBytes int64
	Remote        string
	Path          string
	Files         *DoorFiles
	Net           DoorNet
	Model         DoorModel
	User          DoorUser
	DurationMS    int64
}

type DoorUser struct {
	Op     string
	Text   string
	Answer string
}

type DoorModel struct {
	InputTokens  int64
	OutputTokens int64
	CostMicroUSD int64
	CostUnknown  bool
}

type DoorNet struct {
	Op                string
	Protocol          string
	Host              string
	Port              int
	Local             string
	TLSVersion        string
	ServerName        string
	DatagramsSent     int
	DatagramsReceived int
	Connections       int
	Ended             string
}

type DoorFiles struct {
	Read    []string
	Created []string
	Changed []string
	Renamed []string
	Deleted []string
	More    int
}

type Setting struct {
	Name  string
	Value string
}

func (t RecordType) CallRecord() bool {
	switch t {
	case RecordToolRequested, RecordToolRejected, RecordApprovalResolved, RecordToolStarted,
		RecordToolLaunched, RecordEditWriting, RecordToolCompleted, RecordNotRun, RecordRecovery:
		return true
	}
	return false
}

func (t RecordType) StartsCall() bool {
	switch t {
	case RecordToolRequested, RecordToolRejected, RecordNotRun:
		return true
	}
	return false
}

func (t RecordType) NestedCallRecord() bool {
	return t.CallRecord() || t == RecordExtensionRun || t == RecordExtensionIO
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

func (r Result) ToolResult(call conversation.ToolCall) conversation.ToolResult {
	sent := conversation.ToolResult{CallID: call.ID, Content: r.Content, IsError: r.IsError, Images: r.Images}.Marked(call.Name)
	if r.Instructions.Block != "" {
		sent.Content += "\n\n" + r.Instructions.Block
	}
	return sent
}

func (e Entry) Prompt(stripInstructions func(message string) string) string {
	switch {
	case e.FromZest:
		return ""
	case e.Typed != "":
		return e.Typed
	}
	return StripBlocks(e.Text, stripInstructions)
}
