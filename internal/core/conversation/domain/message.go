package domain

import "strings"

type Role int

const (
	RoleUser Role = iota + 1
	RoleAssistant
)

type BlockKind int

const (
	BlockText BlockKind = iota + 1
	BlockToolCall
	BlockToolResult
	BlockOpaque
)

type ProviderData struct {
	Provider string
	Raw      []byte
}

type ToolCall struct {
	ID    string
	Name  string
	Input []byte
}

type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

type Block struct {
	Kind       BlockKind
	Text       string
	ToolCall   ToolCall
	ToolResult ToolResult
	Provider   ProviderData
}

type Message struct {
	Role   Role
	Blocks []Block
}

func UserText(text string) Message {
	return Message{Role: RoleUser, Blocks: []Block{{Kind: BlockText, Text: text}}}
}

func ToolResults(results []ToolResult) Message {
	blocks := make([]Block, 0, len(results))
	for _, r := range results {
		blocks = append(blocks, Block{Kind: BlockToolResult, ToolResult: r})
	}
	return Message{Role: RoleUser, Blocks: blocks}
}

func (m Message) ToolCalls() []ToolCall {
	var calls []ToolCall
	for _, b := range m.Blocks {
		if b.Kind == BlockToolCall {
			calls = append(calls, b.ToolCall)
		}
	}
	return calls
}

func (m Message) Text() string {
	var parts []string
	for _, b := range m.Blocks {
		if b.Kind == BlockText {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "")
}
