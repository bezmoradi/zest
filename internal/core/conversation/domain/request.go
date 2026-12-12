package domain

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
}

type Request struct {
	Model           string
	System          string
	Tools           []ToolSpec
	Messages        []Message
	MaxOutputTokens int
	NoToolUse       bool
}

type Response struct {
	Message           Message
	Stop              StopReason
	Usage             Usage
	RequestID         string
	CompactBeforeNext bool
}

type TextDelta struct {
	Text    string
	Discard bool
}

type OnText func(TextDelta)
