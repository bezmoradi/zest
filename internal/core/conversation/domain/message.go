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
	BlockImage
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
	Images  []Image
}

type Block struct {
	Kind       BlockKind
	Text       string
	ToolCall   ToolCall
	ToolResult ToolResult
	Image      Image
	Provider   ProviderData
}

type Message struct {
	Role   Role
	Blocks []Block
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
	var b strings.Builder
	apart := false
	for _, block := range m.Blocks {
		if block.Kind != BlockText {
			apart = true
			continue
		}
		if block.Text == "" {
			continue
		}
		if apart && b.Len() > 0 {
			b.WriteString(paragraphBreak(b.String(), block.Text))
		}
		b.WriteString(block.Text)
		apart = false
	}
	return b.String()
}

func paragraphBreak(before, after string) string {
	ends := len(before) - len(strings.TrimRight(before, "\n"))
	starts := len(after) - len(strings.TrimLeft(after, "\n"))
	return strings.Repeat("\n", max(len("\n\n")-ends-starts, 0))
}
