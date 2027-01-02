package domain

import "time"

type NativeHint int

const (
	NativeNone NativeHint = iota
	NativeShell
	NativeTextEditor
)

type ToolSpec struct {
	Name        string
	Description string
	InputSchema []byte
	Native      NativeHint
	ReadOnly    bool
	Role        ToolRole
	Runs        string
	Opening     string
	Servers     []ToolServer
}

type ToolServer struct {
	Name  string
	Tools string
}

type ToolRole int

const (
	RoleHands ToolRole = iota
	RolePlanning
	RoleOrchestrating
)

type Request struct {
	Model           string
	System          string
	Tools           []ToolSpec
	Messages        []Message
	MaxOutputTokens int
	NoToolUse       bool
	PauseCompacted  bool
	Web             bool
	Brief           bool
	Effort          Effort
	DropThinking    bool
	Measured        Measured
	Trace           TraceScope
	OnWait          func(Wait)
	OnQueue         func(waits bool)
}

type Measured struct {
	Model    string
	Messages int
	Tokens   int64
	At       time.Time
}

type Wait struct {
	Cause ErrorKind
	For   time.Duration
}

func (r Request) Waits(cause ErrorKind, d time.Duration) {
	if r.OnWait != nil {
		r.OnWait(Wait{Cause: cause, For: d})
	}
}

func (r Request) Queues(waits bool) {
	if r.OnQueue != nil {
		r.OnQueue(waits)
	}
}

func (r Request) ToolsAtStart() []ToolSpec {
	return ToolsAtStart(r.Messages, r.Tools)
}

func (r Request) ToolsNow() []ToolSpec {
	return ToolsNow(r.Messages, r.Tools)
}

func (r Request) WebAtStart() bool {
	return WebAtStart(r.Messages, r.Web)
}

func (r Request) WebNow() bool {
	return WebNow(r.Messages, r.Web)
}

type TraceScope struct {
	SessionID    string
	RunID        string
	ParentCallID string
}

func (s TraceScope) Fields() []any {
	fields := []any{"run_id", s.RunID}
	if s.ParentCallID != "" {
		fields = append(fields, "parent_call_id", s.ParentCallID)
	}
	return fields
}

type Response struct {
	Message          Message
	Stop             StopReason
	Usage            Usage
	ID               string
	FirstChunk       time.Duration
	RequestID        string
	Model            string
	CompactAt        int64
	CompactionFailed bool
	EffortResent     bool
	Notice           string
	Summary          string
	Web              []WebCall
}

type TextDelta struct {
	Begun   bool
	Text    string
	Apart   bool
	Discard bool
	Broken  bool
	Web     WebCall
}

type OnText func(TextDelta)
