package domain

import (
	"slices"
	"strings"
)

const paragraphBreak = "\n\n"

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
	Model    string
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
	Date   string
	Mode   Mode
	Web    WebSwitch
	Tools  ToolChanges
	Guide  GuideSent
	Effort string

	ByUser []string
	Note   string
	From   Speaker
}

type Speaker string

const (
	SpeakerZest    Speaker = "zest"
	SpeakerProgram Speaker = "program"
)

func ToolResults(results []ToolResult) Message {
	blocks := make([]Block, 0, len(results))
	for _, r := range results {
		blocks = append(blocks, Block{Kind: BlockToolResult, ToolResult: r})
	}
	return Message{Role: RoleUser, Blocks: blocks}
}

func (m Message) SaysSomethingNew() bool {
	return m.Role == RoleUser && slices.ContainsFunc(m.Blocks, func(b Block) bool { return b.Kind == BlockText || b.Kind == BlockImage })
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
	var parts TextParts
	for _, block := range m.Blocks {
		if block.Kind != BlockText {
			parts.Apart()
			continue
		}
		b.WriteString(parts.Next(block.Text))
	}
	return b.String()
}

type TextParts struct {
	started  bool
	apart    bool
	newlines int
}

func (p *TextParts) Apart() {
	p.apart = true
}

func (p *TextParts) Next(text string) string {
	if text == "" {
		return ""
	}
	if p.apart && p.started {
		starts := len(text) - len(strings.TrimLeft(text, "\n"))
		text = strings.Repeat("\n", max(len(paragraphBreak)-p.newlines-starts, 0)) + text
	}
	ends := len(text) - len(strings.TrimRight(text, "\n"))
	if ends == len(text) {
		ends += p.newlines
	}
	p.started, p.apart, p.newlines = true, false, ends
	return text
}

func (m Message) Images() []Image {
	var images []Image
	for _, b := range m.Blocks {
		if b.Kind == BlockImage {
			images = append(images, b.Image)
		}
	}
	return images
}

func HasImages(messages []Message) bool {
	return slices.ContainsFunc(messages, func(m Message) bool {
		return slices.ContainsFunc(m.Blocks, func(b Block) bool { return b.Kind == BlockImage || len(b.ToolResult.Images) > 0 })
	})
}
